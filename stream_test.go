package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDemoParticlesDuringFetch(t *testing.T) {
	a := &application{phase: scanning, review: review{mode: modeDemo, w: 80, h: 24}}
	a.demo(1900 * time.Millisecond)
	if a.progress.read().stage != fetch || len(a.feed.quotes) == 0 || len(a.feed.names) == 0 {
		t.Fatal("missing thread preview")
	}
}

func TestPreviewIgnoresNestedAndProtectedMedia(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	p, _ := embeddedPolicy()
	p.Images.Cache = false
	if _, err := db.Exec(cacheSchema); err != nil {
		t.Fatal(err)
	}
	feed := &scanFeed{}
	loader, err := p.newImageLoader(ctx, db, db, feed)
	if err != nil {
		t.Fatal(err)
	}
	tr := warmThread("first", "second", "safe", "nested")
	tr.Root.ReplyCount = 3
	for i := range tr.Replies {
		post := &tr.Replies[i].Post
		post.Record.Reply = &replyRef{}
		post.Record.Reply.Parent.URI = "root"
		post.Embed.Thumbnail = "https://cdn.bsky.app/img/test"
		if i >= 2 {
			post.Embed.Thumbnail = "https://cdn.bsky.app/img/excluded"
		}
	}
	first := obj{"post": tr.Replies[0].Post, "replies": []obj{{"post": tr.Replies[3].Post}}}
	raw, _ := json.Marshal(obj{"thread": obj{"post": tr.Root, "replies": []obj{first, {"post": tr.Replies[1].Post}, {"post": tr.Replies[2].Post}}}})
	downloads := 0
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.Host == "cdn.bsky.app" {
			downloads++
			if r.URL.Path != "/img/test" || strings.Join(feed.quotes, " ") != "“first” “second”" {
				t.Fatal("unexpected media or preview", r.URL, feed.quotes)
			}
			return response(200, string(demoPicture().Data))
		}
		if !strings.HasSuffix(r.URL.Path, ".getPostThread") {
			t.Fatal(r.URL)
		}
		return response(200, string(raw))
	})
	sample, err := loadThread(ctx, db, "root", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	a := application{ctx: ctx, db: db, review: review{p: p, meter: &meter{limits: p.Budget}}}
	result := a.analyzeThread(sky{}, graph{protected: map[string]bool{"did:safe": true}}, sample, loader)
	if result.err != nil || downloads != 1 || len(result.t.Replies) != 2 || len(result.t.Replies[1].Pictures[0].Data) == 0 {
		t.Fatal("wrong analysis inputs", result.err, downloads)
	}
}
