package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMirrorSync(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	s := sky{"https://example.test/", "did:me"}
	head := "one"
	pages := 0
	mock(t, func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/com.atproto.sync.getLatestCommit":
			return response(200, fmt.Sprintf(`{"cid":"%s"}`, head))
		case "/com.atproto.repo.listRecords":
			pages++
			kind := r.URL.Query().Get("collection")
			subject := "did:" + head
			if head == "racing" {
				head = "stable"
			}
			if head == "broken" {
				return response(500, "{}")
			}
			return response(200, fmt.Sprintf(`{"records":[{"value":{"$type":"%s","subject":"%s"}}]}`, kind, subject))
		}
		t.Fatal(r.URL)
		return nil
	})
	for _, test := range []struct {
		did, commit, expected string
		pages                 int
	}{
		{"did:me", "one", "one", 2},
		{"did:me", "one", "one", 2},
		{"did:other", "one", "one", 4},
		{"did:me", "two", "two", 6},
		{"did:me", "racing", "stable", 10},
	} {
		s.did = test.did
		head = test.commit
		g, err := s.snapshot(ctx, db, false, nil)
		if err != nil || pages != test.pages || !g.protected["did:"+test.expected] || len(g.protected) != 2 {
			t.Fatal(test, pages, g, err)
		}
	}
	head = "broken"
	if _, err := s.snapshot(ctx, db, false, nil); err == nil {
		t.Fatal("failed refresh used stale data")
	}
	if _, ok, err := loadGraph(ctx, db, s.did, "stable"); !ok || err != nil {
		t.Fatal("lost stable snapshot", err)
	}
}

func TestWriteThrough(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	s := sky{"https://example.test/", "did:me"}
	g := graph{head: "before", following: []string{}, blocked: []string{"did:old"}}
	if err := g.save(ctx, db, s.did, nil, nil); err != nil {
		t.Fatal(err)
	}
	head := "before"
	reads := 0
	mock(t, func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/com.atproto.server.createSession":
			return response(200, `{"did":"did:me","accessJwt":"token"}`)
		case "/com.atproto.sync.getLatestCommit":
			return response(200, fmt.Sprintf(`{"cid":"%s"}`, head))
		case "/com.atproto.repo.listRecords":
			reads++
			if r.URL.Query().Get("collection") != "app.bsky.graph.follow" {
				t.Fatal("blocks fetched again")
			}
			return response(200, `{"records":[{"value":{"$type":"app.bsky.graph.follow","subject":"did:friend"}}]}`)
		case "/com.atproto.repo.applyWrites":
			head = "after"
			return response(200, `{"commit":{"cid":"after"},"results":[{"uri":"at://record","cid":"block-cid"}]}`)
		}
		t.Fatal(r.URL)
		return nil
	})
	n, err := s.block(ctx, db, "password", []string{"did:friend", "did:new", "did:old"}, nil)
	if n != 1 || err != nil {
		t.Fatal(n, err)
	}
	g, err = s.snapshot(ctx, db, false, nil)
	if err != nil || reads != 1 || !g.protected["did:friend"] || !g.protected["did:new"] || !g.protected["did:old"] {
		t.Fatal(g, reads, err)
	}
	var count int
	err = db.QueryRow("SELECT count(*) FROM block_history WHERE account='did:me' AND subject='did:new' AND record_uri='at://record' AND record_cid='block-cid'").Scan(&count)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestBranchExpiry(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if err := prepareThreads(ctx, db); err != nil {
		t.Fatal(err)
	}
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		res := response(200, `{"thread":{"post":{"uri":"root","record":{"text":"hello"}}}}`)
		res.Header = http.Header{"Cache-Control": {"public, max-age=30"}}
		return res
	})
	for i, want := range []bool{false, true, false} {
		if i == 2 {
			if _, err := db.Exec("UPDATE branches SET expires=0"); err != nil {
				t.Fatal(err)
			}
		}
		root, hit, err := getBranch(ctx, db, "root", false)
		if err != nil || hit != want || root.Post.Record.Text != "hello" {
			t.Fatal(root, hit, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	for _, header := range []string{"private", "no-store", "no-cache"} {
		if freshness(http.Header{"Cache-Control": {strings.Join([]string{"public", "max-age=30", header}, ",")}}) != 0 {
			t.Fatal(header)
		}
	}
}
