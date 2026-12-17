package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Hold back the second branch until the first branch is already on screen.
func TestThreadStreamsBeforeNextBranch(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	p, _ := embeddedPolicy()
	p.Images.Cache = false
	feed := &scanFeed{}
	loader, err := p.newImageLoader(ctx, db, db, feed)
	if err != nil {
		t.Fatal(err)
	}
	makePost := func(id, author string) post {
		var v post
		v.URI = id
		v.Author.DID = "did:" + author
		v.Record.Text = id
		return v
	}
	root := makePost("root", "op")
	first := makePost("first", "a")
	first.ReplyCount = 1
	first.Embed.Thumbnail = "https://cdn.bsky.app/img/test"
	safe := makePost("safe", "safe")
	safe.Embed.Thumbnail = "https://cdn.bsky.app/img/excluded"
	last := makePost("last", "b")
	last.Embed = first.Embed
	jpeg := demoPicture().Data
	downloads := 0
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.Host == "cdn.bsky.app" {
			downloads++
			if r.URL.Path != "/img/test" {
				t.Error("protected media fetched")
			}
			return response(200, string(jpeg))
		}
		var tree branch
		switch r.URL.Query().Get("uri") {
		case "root":
			tree = branch{root, []branch{{Post: first}, {Post: safe}, {Post: makePost("self", "op")}}}
		case "first":
			deadline := time.Now().Add(2 * time.Second)
			for {
				feed.mu.Lock()
				ready := len(feed.images) == 1
				quotes := strings.Join(feed.quotes, " ")
				feed.mu.Unlock()
				if quotes != "“first”" {
					t.Fatal("unexpected preview", quotes)
				}
				if ready {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("image did not arrive during fetch")
				}
				time.Sleep(time.Millisecond)
			}
			tree = branch{first, []branch{{Post: last}}}
		default:
			t.Fatal(r.URL)
		}
		raw, _ := json.Marshal(obj{"thread": tree})
		return response(200, string(raw))
	})
	var tr tracker
	protected := map[string]bool{"did:safe": true}
	sample, err := loader.streamThread(ctx, "root", tr.record, scanOptions{}, protected)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.quotes) != 2 || tr.read().stage != fetch {
		t.Fatal(feed.quotes, tr.read())
	}
	sample.Replies = sample.unprotectedReplies(protected)
	if len(sample.Replies) != 2 {
		t.Fatal("wrong number of replies")
	}
	if err = loader.finish(ctx, &sample, tr.record); err != nil {
		t.Fatal(err)
	}
	if downloads != 1 || len(sample.Replies[1].Pictures[0].Data) == 0 || tr.read().stage != fetch {
		t.Fatal("duplicate download or premature analysis", downloads)
	}
}

func TestDemoParticlesDuringFetch(t *testing.T) {
	a := &application{phase: scanning, review: review{mode: modeDemo, w: 80, h: 24}}
	a.demo(1900 * time.Millisecond)
	if a.progress.read().stage != fetch || len(a.feed.images) == 0 || len(a.feed.quotes) == 0 || len(a.feed.names) == 0 {
		t.Fatal("missing thread preview")
	}
}
