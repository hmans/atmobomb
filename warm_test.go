package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func warmThread(ids ...string) thread {
	var root post
	root.URI = "root"
	root.Author.DID = "did:root"
	root.ReplyCount = len(ids)
	tr := thread{Root: root, Synced: time.Now().Unix()}
	for _, id := range ids {
		var p post
		p.URI = id
		p.Record.Text = id
		p.Author.DID = "did:" + strings.Split(id, "/")[0]
		tr.Replies = append(tr.Replies, makeReply(p, root))
	}
	return tr
}

func TestSavedReviewIsLocalAndScoped(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	mock(t, func(r *http.Request) *http.Response {
		t.Errorf("unexpected request %s", r.URL.Host)
		return response(403, "")
	})
	if _, err := db.Exec(cacheSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := readSnapshot(ctx, db, "root"); err != nil {
		t.Fatal(err)
	}
	tr := warmThread("me", "follow", "blocked", "safe", "other")
	if err := saveSnapshot(ctx, db, tr); err != nil {
		t.Fatal(err)
	}
	g := graph{head: "head", following: []string{"did:follow"}, blocked: []string{"did:blocked"}}
	if err := g.save(ctx, db, "did:me", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO safe_accounts VALUES('did:me','did:safe','safe'); INSERT INTO review_sources VALUES('@me','/profile/test/post/123','did:me','root')"); err != nil {
		t.Fatal(err)
	}
	a := application{ctx: ctx, db: db, key: "unused", link: "https://bsky.app/profile/test/post/123/?x=1", review: review{owner: "@me", meter: &meter{}}}
	result, ok := a.savedReview(db)
	if !ok || !result.t.Snapshot || result.s.base != "" || len(result.t.Replies) != 1 || result.t.Replies[0].Post.URI != "other" || a.meter.read().Manual != 0 {
		t.Fatal("wrong preview", result.err, result.t.Excluded)
	}
	a.owner = "@other"
	if _, ok := a.savedReview(db); ok {
		t.Fatal("cross-account preview")
	}
	pic := picture{URL: "https://cdn.bsky.app/img/test"}
	if err := pic.load(ctx, db, imageOptions{}, true); err == nil {
		t.Fatal("missing image")
	}
}

func TestRefreshPreservesReviewAndGuardsLive(t *testing.T) {
	a := application{all: true, still: true, review: review{mode: modeLive, w: 120, h: 40}}
	saved := warmThread("a", "b/1", "b/2", "c")
	saved.Snapshot = true
	a.finishScan(scanned{s: sky{did: "me"}, t: saved})
	for i, c := range a.list {
		if c.did == "did:b" {
			a.pos = i
			a.item = 1
			a.detail = true
			a.toggle(i)
		} else if c.did == "did:c" {
			a.list[i].safe = true
		} else {
			a.toggle(i)
		}
	}
	a.update(ctrlB())
	if len(a.pending) > 0 {
		t.Fatal("preview enabled live blocks")
	}
	for _, bad := range []scanned{{err: errors.New("offline")}, {s: sky{did: "other", base: "verified"}, t: warmThread("x")}} {
		a.update(refreshed{bad})
		a.update(ctrlB())
		if len(a.pending) > 0 || len(a.list) != 3 {
			t.Fatal("failed refresh enabled blocks or lost preview")
		}
	}
	fresh := warmThread("new", "c", "b/2", "b/1")
	a.update(refreshed{scanned{s: sky{did: "me", base: "verified"}, t: fresh}})
	c := a.list[a.pos]
	if c.did != "did:b" || !a.detail || c.items[a.item].Post.URI != "b/2" || len(a.selected) != 1 || !a.selected[a.pos] || a.feedback != "New replies 1 · New candidates 1" {
		t.Fatal("lost review", c.did, a.item, a.selected, a.feedback)
	}
	for _, c := range a.list {
		if c.did == "did:c" && !c.safe {
			t.Fatal("lost safe mark")
		}
	}
	a.update(ctrlB())
	if len(a.pending) != 1 || a.ids()[0] != "did:b" {
		t.Fatal("incorrect confirmation")
	}
}

func TestRefreshChecksFourBatchesInOrder(t *testing.T) {
	var ids []string
	for i := range 121 {
		ids = append(ids, fmt.Sprint(i))
	}
	tr := warmThread(ids...)
	byURI := map[string]post{"root": tr.Root}
	for _, r := range tr.Replies {
		byURI[r.Post.URI] = r.Post
	}
	var active atomic.Int32
	ready := make(chan struct{})
	mock(t, func(r *http.Request) *http.Response {
		n := active.Add(1)
		defer active.Add(-1)
		if n > 4 {
			t.Error("too many requests")
		}
		if n == 4 {
			close(ready)
		}
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
			t.Error("sequential refresh")
			return response(400, "")
		}
		var batch []post
		for _, uri := range r.URL.Query()["uris"] {
			batch = append(batch, byURI[uri])
		}
		data, _ := json.Marshal(obj{"posts": batch})
		return response(200, string(data))
	})
	var published []string
	_, err := refreshThread(t.Context(), tr, nil, scanOptions{onReply: func(p post) { published = append(published, p.URI) }})
	if err != nil || strings.Join(published, ",") != strings.Join(ids, ",") {
		t.Fatal("incorrect publish order", err)
	}
}

func TestRefreshKeepsReportFilter(t *testing.T) {
	a := application{all: true, still: true, review: review{mode: modeDry, w: 110, h: 38}}
	repeated := func(ids ...string) thread {
		tr := warmThread(ids...)
		for i := range tr.Replies {
			tr.Replies[i].Post.Record.Text = "same repeated text"
		}
		return tr
	}
	a.finishScan(scanned{s: sky{did: "me"}, t: repeated("a", "b")})
	a.openReport()
	a.applyFilter(a.stats.rows[0])
	a.toggle(1)
	a.pos = 1
	did := a.list[1].did
	a.update(refreshed{scanned{s: sky{did: "me", base: "verified"}, t: repeated("b", "c", "a")}})
	if a.filter == nil || len(a.list) != 3 || a.list[a.pos].did != did || !a.selected[a.pos] {
		t.Fatal("lost filter or selection")
	}
	a.returnToReport()
	if a.stats == nil || len(a.stats.rows[0].hits) != 3 {
		t.Fatal("stale report")
	}
}
