//go:build integration

package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// Read public Bluesky data only.
func TestBluesky(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s, err := account(ctx, "bsky.app")
	if err != nil {
		t.Fatal(err)
	}
	db := testDB(t)
	g, err := s.snapshot(ctx, db, forReview, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("protected", len(g.protected))
	var trk tracker
	if _, err = s.snapshot(ctx, db, forReview, trk.record); err != nil {
		t.Fatal(err)
	}
	t.Log(trk.read().details)
}

func TestBlueskyDirectReplies(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	db := testDB(t)
	tr, err := download(ctx, db, "https://bsky.app/profile/bsky.app/post/3n4sxk6gikc2n", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("replies", len(tr.Replies), "gaps", tr.Gaps)
	for _, r := range tr.Replies {
		if r.Post.Record.Reply == nil || r.Post.Record.Reply.Parent.URI != tr.Root.URI {
			t.Fatal("not a direct reply")
		}
	}
	cached, err := loadThread(ctx, db, tr.Root.URI, nil, true)
	if err != nil || !cached.Snapshot || len(cached.Replies) != len(tr.Replies) {
		t.Fatal("snapshot mismatch", err)
	}
	refreshed, err := loadThread(ctx, db, tr.Root.URI, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("refreshed", len(refreshed.Replies), "unchanged", refreshed.Cached, "gaps", refreshed.Gaps)
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range tr.Replies {
		if len(r.Pictures) == 0 || r.Pictures[0].URL == "" {
			continue
		}
		tr.Replies = tr.Replies[i : i+1]
		loader, err := p.newImageLoader(ctx, db, db, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = loader.finish(ctx, &tr, nil); err != nil {
			t.Fatal(err)
		}
		if len(tr.Replies[0].Pictures[0].Data) == 0 {
			t.Fatal("image download failed")
		}
		return
	}
	t.Fatal("no image in test thread")
}

func TestOpenRouter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("no OpenRouter key")
	}
	ledger, err := openMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	sample := demoThread()
	sample.Replies = sample.Replies[2:3]
	p.Images.Enabled = true
	sample.Replies[0].Scores = nil
	db, err := cache()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, err := newMeter(ctx, ledger, p.Budget)
	if err != nil {
		t.Fatal(err)
	}
	p.discover(ctx, ledger, b, &sample, "integration", key, int64(p.ThemeBudget*dollar))
	p.categories = sample.categories
	if sample.Replies[0].Scores, err = p.decide(ctx, db, b, key, sample.Root.Record.Text, sample.Replies[0]); err != nil {
		t.Fatal(err)
	}
	if len(sample.Replies[0].Scores) == 0 {
		t.Fatal(b.read())
	}
	class := sample.Replies[0].Pictures[0].Class
	if class.Name == "" {
		t.Fatal("missing image classification")
	}
	t.Log(class, sample.Replies[0].Scores, b.read())
}

func TestMemeVision(t *testing.T) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("no key")
	}
	db, err := openMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := config("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := newMeter(t.Context(), db, p.Budget)
	if err != nil {
		t.Fatal(err)
	}
	quote, err := memeQuote(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if quote.max > int64(p.Images.MemeBudget*dollar) {
		t.Skip("insufficient meme budget")
	}
	pic := demoPicture()
	labels, err := identifyMemes(t.Context(), b, key, quote, []*visualGroup{{pics: []*picture{&pic}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(labels, b.read().Run)
}
