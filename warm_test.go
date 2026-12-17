package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
	if err := g.save(ctx, db, "did:me"); err != nil {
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
	a := application{still: true, review: review{mode: modeLive, w: 120, h: 40}}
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

func TestRefreshKeepsReportFilter(t *testing.T) {
	a := application{still: true, review: review{mode: modeDry, w: 110, h: 38}}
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

func TestShowAllAccounts(t *testing.T) {
	p, _ := samplePolicy()
	a := application{still: true, review: review{p: p, w: 100, h: 25, mode: modeDry}}
	saved := warmThread("blocked/1", "blocked/2", "root", "follow", "safe", "one/1", "one/2", "two", "three")
	saved.Replies = saved.unprotectedReplies(map[string]bool{"did:blocked": true, "did:follow": true, "did:safe": true})
	saved.Snapshot = true
	a.finishScan(scanned{s: sky{did: "me"}, t: saved})
	if len(a.list) != 3 || len(a.selected) != 0 {
		t.Fatal("expected all eligible accounts by default")
	}
	a.toggleAllAccounts()
	if len(a.list) != 0 || len(a.hidden) != 3 || !strings.Contains(a.View().Content, "0/3 · a show all · 4 excluded") {
		t.Fatal(a.View().Content)
	}
	press := func(key rune) { a.Update(tea.KeyPressMsg{Code: key}) }
	press('a')
	if len(a.list) != 3 || len(a.selected) != 0 || len(a.list[0].items) != 2 {
		t.Fatal("unexpected expansion")
	}
	press(tea.KeyDown)
	press(tea.KeySpace)
	picked := a.list[a.pos].did
	fresh := warmThread("one/1", "one/2", "two", "three", "new")
	fresh.Replies[4].Scores = map[string]float64{p.categories[0].ID: 1}
	a.Update(refreshed{scanned{s: sky{did: "me", base: "verified"}, t: fresh}})
	if len(a.list) != 4 || a.list[a.pos].did != picked || !a.selected[a.pos] || len(a.selected) != 1 {
		t.Fatal("lost scope or selection on refresh")
	}
	press('a')
	if len(a.list) != 2 || len(a.hidden) != 2 || !a.selected[a.pos] || a.list[a.pos].did != picked {
		t.Fatal("lost manual pick")
	}
	a.confirmSelection()
	if len(a.ids()) != 1 || a.ids()[0] != picked {
		t.Fatal("wrong confirmation", a.ids())
	}
}

func TestReopenWithoutScores(t *testing.T) {
	p, _ := embeddedPolicy()
	tr := warmThread("one", "two")
	tr.Snapshot = true
	for _, fail := range []bool{false, true} {
		a := application{started: time.Now(), key: "fake", review: review{p: p, w: 100, h: 32, mode: modeLive, meter: &meter{}}}
		saved := scanned{s: sky{did: "me"}, t: tr}
		_, cmd := a.update(preview{saved})
		if cmd == nil || a.phase != scanning || a.reopening == nil {
			t.Fatal("expected foreground refresh")
		}
		a.progress.record(analyze, 1, 2, "1 / 2 replies")
		screen := a.View().Content
		if !strings.Contains(screen, "Analyzing saved thread") || !strings.Contains(screen, "50%") || strings.Contains(screen, "Unclassified") {
			t.Fatal(screen)
		}
		if fail {
			a.update(scanned{err: errors.New("offline")})
			if a.server.base != "" || a.refreshStatus == "" {
				t.Fatal("unsafe fallback")
			}
		} else {
			fresh := warmThread("one", "two")
			fresh.categories = demoCategories()
			fresh.Replies[0].Scores = map[string]float64{"death_wish": .95}
			if a.needsAnalysis(fresh) {
				t.Fatal("usable scores should open immediately")
			}
			a.update(scanned{s: sky{did: "me", base: "verified"}, t: fresh})
			if len(a.selected) != 1 || a.server.base == "" {
				t.Fatal("lost recommendations")
			}
		}
		if a.phase != reviewing || a.reopening != nil || len(a.list) != 2 {
			t.Fatal(a.phase)
		}
		a.key = ""
		if a.needsAnalysis(tr) {
			t.Fatal("offline review should open immediately")
		}
	}
}

func TestSavedPreviewShowsCachedCategories(t *testing.T) {
	m := review{w: 64, h: 24, savedAt: "17 Dec 21:48", refreshStatus: "Checking for changes…", discoveryStatus: "8 cached categories"}
	rows := strings.Join(m.rosterHeader(), " ")
	if !strings.Contains(rows, m.refreshStatus) || !strings.Contains(rows, m.discoveryStatus) {
		t.Fatal(rows)
	}
}
