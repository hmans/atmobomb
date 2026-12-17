package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const retainFor = 7 * 24 * time.Hour

// Persist only public post fields and parent links. Rebuild media and apply
// the current account's exclusions before looking up model decisions.
type savedPost struct {
	HiddenByAuthor bool `json:",omitempty"`
	Post           post
	Parent         string
}

func prepareSnapshots(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS snapshots(
 uri TEXT PRIMARY KEY, synced INTEGER NOT NULL, gaps INTEGER NOT NULL, posts BLOB NOT NULL)`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM snapshots WHERE synced<?", time.Now().Add(-retainFor).Unix())
	return err
}

func readSnapshot(ctx context.Context, db *sql.DB, uri string) (thread, error) {
	var t thread
	if err := prepareSnapshots(ctx, db); err != nil {
		return t, err
	}
	return storedSnapshot(ctx, db, uri)
}

func storedSnapshot(ctx context.Context, db *sql.DB, uri string) (thread, error) {
	var t thread
	var raw []byte
	err := db.QueryRowContext(ctx, "SELECT synced,gaps,posts FROM snapshots WHERE uri=?", uri).Scan(&t.Synced, &t.Gaps, &raw)
	if err == sql.ErrNoRows {
		return thread{}, nil
	}
	if err != nil {
		return thread{}, err
	}
	var nodes []savedPost
	if json.Unmarshal(raw, &nodes) != nil || len(nodes) == 0 || nodes[0].Post.URI != uri {
		return thread{}, nil
	}
	t.Root = nodes[0].Post
	// Old snapshots include descendants and gaps from deeper branches.
	for _, node := range nodes[1:] {
		if node.Parent == uri && (node.Post.Record.Reply == nil || node.Post.Record.Reply.Parent.URI == uri) {
			r := makeReply(node.Post, t.Root)
			r.HiddenByAuthor = node.HiddenByAuthor
			t.Replies = append(t.Replies, r)
		}
	}
	t.Gaps = max(0, t.Root.ReplyCount-len(t.Replies))
	t.Cached = len(t.Replies)
	t.Snapshot = true
	return t, nil
}

func saveSnapshot(ctx context.Context, db *sql.DB, t thread) error {
	nodes := make([]savedPost, 1, len(t.Replies)+1)
	nodes[0].Post = t.Root
	for _, r := range t.Replies {
		nodes = append(nodes, savedPost{Post: r.Post, Parent: r.ParentURI, HiddenByAuthor: r.HiddenByAuthor})
	}
	raw, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO snapshots VALUES(?,?,?,?) ON CONFLICT(uri) DO UPDATE SET
 synced=excluded.synced,gaps=excluded.gaps,posts=excluded.posts WHERE excluded.synced>=snapshots.synced`, t.Root.URI, t.Synced, t.Gaps, raw)
	return err
}

func loadThread(ctx context.Context, db *sql.DB, uri string, progress report, cached bool) (thread, error) {
	old, err := readSnapshot(ctx, db, uri)
	if err != nil {
		return thread{}, err
	}
	if cached {
		if !old.Snapshot {
			return thread{}, fmt.Errorf("no saved thread, run without --cached first")
		}
		progress.update(fetch, 0, 0, fmt.Sprintf("%d cached replies", old.Cached))
		return old, nil
	}
	started := time.Now().Unix()
	t, err := directReplies(ctx, uri, old)
	if err != nil {
		return thread{}, err
	}
	t.Synced = started
	progress.update(fetch, len(t.Replies), 0, fmt.Sprintf("%d direct replies · %d gaps", len(t.Replies), t.Gaps))
	return t, saveSnapshot(ctx, db, t)
}
