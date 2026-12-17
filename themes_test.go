package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const embeddingRates = `{"data":{"endpoints":[{"tag":"azure"},{"tag":"openai","context_length":8192,"pricing":{"prompt":"0.00000002","completion":"0"}}]}}`

func themeSample() thread {
	t := demoReportThread()
	t.Replies = t.Replies[5:]
	t.Replies = append(t.Replies, t.Replies[0], reply{})
	for i := range t.Replies {
		t.Replies[i].Theme = nil
	}
	t.Replies[4].Post.Author.DID = t.Replies[0].Post.Author.DID
	return t
}

func TestThemeScan(t *testing.T) {
	db := testDB(t)
	p, _ := embeddedPolicy()
	b := testMeter(t, db, p.Budget)
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		switch r.URL.String() {
		case router + "models/" + embeddingModel + "/endpoints":
			return response(200, embeddingRates)
		case router + "models/" + memeModel + "/endpoints":
			return response(200, memeRates)
		case embeddingEndpoint:
			var req struct {
				Input      []string
				Dimensions int
				Provider   struct{ Only []string }
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Input) != 3 || req.Dimensions != dimensions || strings.Join(req.Provider.Only, ",") != "openai" {
				t.Fatal(req, err)
			}
			var data []obj
			for _, i := range []int{2, 0, 1} {
				v := make([]float32, dimensions)
				v[0] = 10
				v[i+1] = 1
				data = append(data, obj{"embedding": v, "index": i})
			}
			raw, _ := json.Marshal(obj{"model": "text-embedding-3-small", "data": data, "usage": obj{"prompt_tokens": 50}})
			return response(200, string(raw))
		case memeEndpoint:
			return response(200, fmt.Sprintf(`{"usage":{"cost":0.0001},"choices":[{"message":{"content":%q}}]}`, `{"group_1":"Water use"}`))
		}
		t.Fatal(r.URL)
		return nil
	})
	for _, key := range []string{"fake", "", "fake"} {
		sample := themeSample()
		p.findThemes(t.Context(), db, b, &sample, key, nil)
		list := p.candidates(sample, true)
		report := buildReport(p, list)
		if len(report.rows) != 1 || report.rows[0].label != "Water use" || len(report.rows[0].hits) != 3 {
			t.Fatal(report.rows, sample.ThemeStatus)
		}
		m := review{stats: report}
		m.reportKey("enter")
		if len(m.list) != 3 || len(m.selected) != 0 {
			t.Fatal("theme changed selection")
		}
		for _, c := range m.list {
			if c.suggested() {
				t.Fatal("theme changed recommendation")
			}
		}
	}
	if calls != 4 || b.read().Run != 101000 || b.read().Held != 0 || b.read().Images != 0 {
		t.Fatal(calls, b.read())
	}
}

func TestThemeLimits(t *testing.T) {
	for _, mode := range []string{"zero", "local", "price", "budget", "missing cost", "invalid vectors"} {
		t.Run(mode, func(t *testing.T) {
			db := testDB(t)
			p, _ := embeddedPolicy()
			key := "fake"
			switch mode {
			case "zero":
				p.ThemeBudget = 0
			case "local":
				key = ""
			case "budget":
				p.Budget.Run = .00001
			}
			b := testMeter(t, db, p.Budget)
			posts := 0
			mock(t, func(r *http.Request) *http.Response {
				if mode == "zero" || mode == "local" {
					t.Fatal("unexpected network")
				}
				if r.Method == "GET" {
					if mode == "price" {
						return response(200, strings.ReplaceAll(embeddingRates, "00000002", "00000003"))
					}
					return response(200, embeddingRates)
				}
				posts++
				if mode == "missing cost" {
					return response(200, `{}`)
				}
				if mode == "invalid vectors" {
					return response(200, `{"usage":{"cost":0.00001},"data":[]}`)
				}
				t.Fatal("unexpected paid request")
				return nil
			})
			sample := themeSample()
			p.findThemes(t.Context(), db, b, &sample, key, nil)
			if mode == "missing cost" && b.read().Held == 0 {
				t.Fatal("missing reservation")
			}
			if posts > 1 || sample.Replies[0].Theme != nil {
				t.Fatal("invalid fallback")
			}
		})
	}
}

func TestFixedThemeAnchor(t *testing.T) {
	var texts []*themeText
	for i, v := range [][]float32{{1, 0}, {.8, .6}, {.28, .96}} {
		text := fmt.Sprint(i)
		r := &reply{}
		r.Post.Author.DID = text
		texts = append(texts, &themeText{text: text, vector: v, replies: []*reply{r}})
	}
	if len(groupThemes(t.Context(), texts)) != 0 {
		t.Fatal("similarity chain")
	}
	texts[2].vector = []float32{1, 0}
	texts[2].replies[0].Post.Author.DID = "1"
	if len(groupThemes(t.Context(), texts)) != 0 {
		t.Fatal("counted the same author twice")
	}
}

func TestThemeMembersMustAgree(t *testing.T) {
	// Both replies resemble the anchor but point in opposite directions
	// on the second axis. Only the coherent set should become a theme.
	var texts []*themeText
	for i, v := range [][]float32{{1, 0}, {.6, .8}, {.6, -.8}} {
		r := &reply{}
		r.Post.Author.DID = fmt.Sprint(i)
		texts = append(texts, &themeText{text: fmt.Sprint(i), vector: v, replies: []*reply{r}})
	}
	if len(groupThemes(t.Context(), texts)) != 0 {
		t.Fatal("unrelated members joined a broad theme")
	}
	texts[2].vector = []float32{.8, .6}
	if len(groupThemes(t.Context(), texts)) != 1 {
		t.Fatal("missed coherent theme")
	}
}
