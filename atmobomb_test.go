package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func mock(t *testing.T, fn roundTrip) {
	old := client.Transport
	client.Transport = fn
	t.Cleanup(func() { client.Transport = old })
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestBlockGuard(t *testing.T) {
	for _, test := range []string{"success", "missing records", "changed commit", "wrong account", "pagination failure", "all protected"} {
		t.Run(test, func(t *testing.T) {
			writes := 0
			mock(t, func(r *http.Request) *http.Response {
				switch r.URL.Path {
				case "/xrpc/com.atproto.sync.getLatestCommit":
					return response(200, `{"cid":"before"}`)
				case "/xrpc/com.atproto.repo.listRecords":
					if test == "missing records" {
						return response(200, "{}")
					}
					if r.URL.Query().Get("collection") == "app.bsky.graph.block" {
						return response(200, `{"records":[{"value":{"$type":"app.bsky.graph.block","subject":"did:blocked"}}]}`)
					}
					if r.URL.Query().Get("cursor") == "" {
						return response(200, `{"records":[],"cursor":"more"}`)
					}
					if test == "pagination failure" {
						return response(500, "{}")
					}
					return response(200, `{"records":[{"value":{"$type":"app.bsky.graph.follow","subject":"did:followed"}}]}`)
				case "/xrpc/com.atproto.repo.applyWrites":
					writes++
					var body struct {
						Repo, SwapCommit string
						Writes           []struct{ Value struct{ Subject string } }
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body.Repo != "did:me" || body.SwapCommit != "before" || len(body.Writes) != 1 || body.Writes[0].Value.Subject != "did:ok" || r.Header.Get("Authorization") != "DPoP token" || r.Header.Get("DPoP") == "" {
						t.Fatalf("unsafe write %+v", body)
					}
					if test == "changed commit" {
						return response(400, `{"error":"InvalidSwap"}`)
					}
					return response(200, `{"commit":{"cid":"after"}}`)
				}
				t.Fatal(r.URL)
				return nil
			})
			db := testDB(t)
			if _, err := db.Exec("INSERT INTO safe_accounts VALUES('did:me','did:safe','old.handle')"); err != nil {
				t.Fatal(err)
			}
			ids := []string{"did:me", "did:followed", "did:blocked", "did:safe"}
			if test != "all protected" {
				ids = append(ids, "did:ok", "did:ok")
			}
			l := testLogin(t)
			if test == "wrong account" {
				l.Session.AccountDID = "did:other"
			}
			n, err := (sky{"https://example.test/xrpc/", "did:me"}).block(context.Background(), db, l, ids, nil, &blockRun{})
			wantWrites, wantCount := 0, 0
			if test == "success" || test == "changed commit" {
				wantWrites = 1
			}
			if test == "success" {
				wantCount = 1
			}
			if writes != wantWrites || n != wantCount || (err == nil) != (test == "success" || test == "all protected") {
				t.Fatalf("writes=%d count=%d err=%v", writes, n, err)
			}
		})
	}
}

func TestDecisionsCache(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE scores(hash BLOB PRIMARY KEY,result TEXT)"); err != nil {
		t.Fatal(err)
	}
	b, err := newMeter(t.Context(), db, limits{1, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	b.rates["liquid/d1.3"] = rate{Provider: "liquid", Context: 65536}
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if r.URL.Path != "/api/v1/decisions" {
			t.Fatal(r.URL)
		}
		if calls == 2 {
			return response(200, `{"answers":{}}`)
		}
		return response(200, `{"usage":{"cost":0.00001},"answers":{"x":{"type":"noul","noul":0.93}}}`)
	})
	p := policy{Model: "liquid/d1.3", categories: []category{{ID: "x", Name: "Rule", Instructions: "Question", Threshold: .8}}}
	for i, root := range []string{"a", "a", "b"} {
		scores, err := p.decide(context.Background(), db, b, "fake", root, demoThread().Replies[0])
		if i < 2 && (err != nil || scores["x"] != .93) {
			t.Fatal(scores, err)
		}
		if i == 2 && err == nil {
			t.Fatal("missing answer accepted")
		}
		p.categories[0].Threshold = .7
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestReview(t *testing.T) {
	p, err := samplePolicy()
	if err != nil {
		t.Fatal(err)
	}
	m := review{list: p.candidates(demoThread(), false), p: p, w: 80, h: 24}
	if len(m.list) != 3 || len(m.list[1].items) != 2 || len(m.selected) != 0 {
		t.Fatal(m.list)
	}
	press := func(key string) {
		msg := tea.KeyPressMsg{Code: rune(key[0]), Text: key}
		if key == "enter" {
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		next, _ := m.Update(msg)
		m = next.(review)
	}
	m.selectSuggestions()
	press("b")
	press("enter")
	if m.approved || len(m.selected) != 2 || m.selected[2] {
		t.Fatal("invalid confirmation or media preselected")
	}
	next, _ := m.Update(ctrlB())
	m = next.(review)
	press("enter")
	if !m.approved {
		t.Fatal("confirmation failed")
	}
	if strings.ContainsRune(clean("\x1b[2J"), 27) {
		t.Fatal("terminal control escaped")
	}
}

func TestDownload(t *testing.T) {
	const root = `{"uri":"at://did:op/app.bsky.feed.post/abc","record":{"text":"root"}}`
	const child = `{"uri":"at://did:a/app.bsky.feed.post/xyz","author":{"did":"did:a"},"record":{"text":"parent","reply":{"parent":{"uri":"at://did:op/app.bsky.feed.post/abc"}},"embed":{"$type":"app.bsky.embed.images"}},"replyCount":1}`
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.Query().Has("actor") {
			return response(200, `{"did":"did:op"}`)
		}
		if strings.HasSuffix(r.URL.Query().Get("uri"), "abc") {
			return response(200, `{"thread":{"post":`+root+`,"replies":[{"post":`+child+`},{"post":`+child+`}]}}`)
		}
		t.Fatal("requested nested reply", r.URL)
		return nil
	})
	tr, err := download(context.Background(), testDB(t), "https://bsky.app/profile/example.org/post/abc", nil)
	if err != nil || len(tr.Replies) != 1 || !tr.Replies[0].Media || tr.Replies[0].Parent != "root" {
		t.Fatal(tr, err)
	}
}

func TestConfigHandle(t *testing.T) {
	t.Chdir(t.TempDir())
	p, err := config("")
	if err != nil || p.Handle != "" {
		t.Fatal(p.Handle, err)
	}
	if _, err = config("missing.toml"); err == nil {
		t.Fatal("missing explicit config ignored")
	}
	for _, name := range []string{"atmobomb.toml", "custom.toml"} {
		data := []byte(`handle = "` + name + `"
model = "test"
[[rules]]
id = "test"
name = "Test"
instructions = "Test."
threshold = 0.9`)
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{"": "atmobomb.toml", "custom.toml": "custom.toml"} {
		p, err = config(path)
		if err != nil || p.Handle != want {
			t.Fatal(p.Handle, err)
		}
	}
}

func samplePolicy() (policy, error) {
	p, err := embeddedPolicy()
	p.categories = demoCategories()
	return p, err
}
