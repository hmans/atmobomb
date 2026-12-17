package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func testMeter(t *testing.T, db *sql.DB, l limits) *meter {
	t.Helper()
	b, err := newMeter(t.Context(), db, l)
	if err != nil {
		t.Fatal(err)
	}
	b.rates["liquid/d1.3"] = rate{Context: 50000, Provider: "liquid"}
	return b
}

func TestAtomicLimits(t *testing.T) {
	for _, l := range []limits{{.001, 1, 1}, {1, .001, 1}, {1, 1, .001}} {
		t.Run(fmt.Sprint(l), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "budget.db")
			db1, err := openDatabase(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db1.Close()
			db2, err := openDatabase(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db2.Close()
			first := testMeter(t, db1, l)
			second := first
			if l.Run == 1 {
				second = testMeter(t, db2, l)
			}
			var success atomic.Int32
			var wg sync.WaitGroup
			for i := range 12 {
				b := []*meter{first, second}[i%2]
				wg.Go(func() {
					if _, err := b.reserve(t.Context(), "liquid/d1.3", false); err == nil {
						success.Add(1)
					}
				})
			}
			wg.Wait()
			if success.Load() != 1 {
				t.Fatal("admitted", success.Load())
			}
			b := testMeter(t, db2, l)
			if b.read().Month != 1000000 || b.read().Run != 0 {
				t.Fatal(b.read())
			}
		})
	}
}

func TestChargeAccounting(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	b := testMeter(t, db, limits{.25, 1, 5})
	ticket, err := b.reserve(ctx, "liquid/d1.3", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.settle(ticket, "5.86e-6"); err != nil {
		t.Fatal(err)
	}
	if s := b.read(); s.Run != 5860 || s.Day != 5860 || s.Images != 5860 || s.Held != 0 {
		t.Fatal(s)
	}
	ticket, err = b.reserve(ctx, "liquid/d1.3", false)
	if err != nil {
		t.Fatal(err)
	}
	if b.settle(ticket, "") == nil || b.read().Held != 1000000 {
		t.Fatal("missing cost released reservation")
	}
	if _, err = b.reserve(ctx, "liquid/d1.3", true); err == nil {
		t.Fatal("continued after missing cost")
	}
	if _, err = db.Exec("UPDATE charges SET stamp=0"); err != nil {
		t.Fatal(err)
	}
	if s := testMeter(t, db, b.limits).read(); s.Month != 0 || s.Day != 0 {
		t.Fatal(s)
	}
}

func TestUnknownPricesStayLocal(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	for _, price := range []string{`{}`, `{"prompt":"0.1","completion":"0"}`, `{"prompt":"0","completion":"0","image":"0.01"}`} {
		b := testMeter(t, db, limits{.25, 1, 5})
		mock(t, func(r *http.Request) *http.Response {
			if !strings.HasSuffix(r.URL.Path, "/endpoints") {
				t.Fatal(r.URL)
			}
			return response(200, `{"data":{"endpoints":[{"tag":"provider","context_length":3000,"pricing":`+price+`}]}}`)
		})
		if _, err := b.reserve(ctx, "unknown/model", true); err == nil || b.read().Run != 0 {
			t.Fatal(price)
		}
	}
}

func TestImageDecisionAndCache(t *testing.T) {
	p, _ := embeddedPolicy()
	p.Images.Enabled = true
	db := testDB(t)
	if _, err := db.Exec("CREATE TABLE scores(hash BLOB PRIMARY KEY,result TEXT)"); err != nil {
		t.Fatal(err)
	}
	b := testMeter(t, db, p.Budget)
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		var payload struct {
			Questions map[string]struct{ Type string }
			State     []struct{ Type string }
			Provider  struct {
				Only      []string
				Fallbacks bool `json:"allow_fallbacks"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Questions["visual_1"].Type != "choice" || payload.Questions["visual_2"].Type != "choice" || len(payload.State) != 3 || payload.State[1].Type != "image_url" || payload.Provider.Fallbacks || len(payload.Provider.Only) != 1 {
			t.Fatal(payload)
		}
		return response(200, `{"usage":{"cost":0.000002},"answers":{"visual_1":{"type":"choice","choice":"Photo","confidence":0.83},"visual_2":{"type":"choice","choice":"Threat","confidence":0.73},"death_wish":{"type":"noul","noul":0.99},"violence":{"type":"noul","noul":0},"ai_hostility":{"type":"noul","noul":0}}}`)
	})
	sample := demoThread()
	for _, key := range []string{"fake", ""} {
		pics := []picture{demoPicture(), {}, demoPicture()}
		sample.Replies[2].Pictures = pics
		scores, err := p.decide(t.Context(), db, b, key, "root", sample.Replies[2])
		if pics[0].Class != (imageClass{"Photo", .83}) || pics[1].Class.Name != "" || pics[2].Class != (imageClass{"Threat", .73}) {
			t.Fatal(pics[0].Class, pics[1].Class, pics[2].Class, err)
		}
		if err != nil || scores["death_wish"] != .99 {
			t.Fatal(scores, err)
		}
	}
	if calls != 1 || b.read().Hits != 1 || b.read().Images != 2000 {
		t.Fatal(calls, b.read())
	}
}

func TestZeroBudgetPreservesReview(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("CREATE TABLE scores(hash BLOB PRIMARY KEY,result TEXT)"); err != nil {
		t.Fatal(err)
	}
	p, _ := embeddedPolicy()
	b := testMeter(t, db, limits{})
	mock(t, func(*http.Request) *http.Response { panic("unexpected network call") })
	sample := demoThread()
	if err := p.analyze(t.Context(), db, b, &sample, "fake", nil); err != nil {
		t.Fatal(err)
	}
	if len(p.candidates(sample, false)) != 4 || b.read().Manual != 5 || b.read().Run != 0 {
		t.Fatal(b.read())
	}
}
