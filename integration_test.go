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
	g, err := s.snapshot(ctx, db, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("protected", len(g.protected))
	var trk tracker
	if _, err = s.snapshot(ctx, db, false, trk.record); err != nil {
		t.Fatal(err)
	}
	t.Log(trk.read().details)
	tr, err := download(ctx, db, "https://bsky.app/profile/bsky.app/post/3n4sxk6gikc2n", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("replies", len(tr.Replies), "gaps", tr.Gaps)
}

func TestOpenRouter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("no OpenRouter key")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	sample := demoThread()
	sample.Replies = sample.Replies[:1]
	sample.Replies[0].Scores = nil
	db, err := cache()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = p.analyze(ctx, db, &sample, key, nil); err != nil {
		t.Fatal(err)
	}
	t.Log(sample.Replies[0].Scores)
}
