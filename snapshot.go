package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

type scanOptions struct {
	cached, live bool
	onReply      func(post)
}

func (opt scanOptions) publish(root, p post) {
	if opt.onReply != nil && root.URI != "" && p.URI != root.URI && p.Author.DID != root.Author.DID {
		opt.onReply(p)
	}
}

const retainFor = 7 * 24 * time.Hour

// Persist only public post fields and parent links. Rebuild media and apply
// the current account's exclusions before looking up model decisions.
type savedPost struct {
	Post   post
	Parent string
}

func readSnapshot(ctx context.Context, db *sql.DB, uri string) (thread, error) {
	var t thread
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS snapshots(
 uri TEXT PRIMARY KEY, synced INTEGER NOT NULL, gaps INTEGER NOT NULL, posts BLOB NOT NULL)`)
	if err != nil {
		return t, err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM snapshots WHERE synced<?", time.Now().Add(-retainFor).Unix())
	if err != nil {
		return t, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, "SELECT synced,gaps,posts FROM snapshots WHERE uri=?", uri).Scan(&t.Synced, &t.Gaps, &raw)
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
	parents := map[string]post{uri: t.Root}
	for _, node := range nodes[1:] {
		parent, ok := parents[node.Parent]
		if !ok {
			return thread{}, nil
		}
		t.Replies = append(t.Replies, makeReply(node.Post, parent))
		parents[node.Post.URI] = node.Post
	}
	t.Cached = len(t.Replies)
	t.Snapshot = true
	return t, nil
}

func saveSnapshot(ctx context.Context, db *sql.DB, t thread) error {
	nodes := make([]savedPost, 1, len(t.Replies)+1)
	nodes[0].Post = t.Root
	for _, r := range t.Replies {
		nodes = append(nodes, savedPost{r.Post, r.ParentURI})
	}
	raw, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO snapshots VALUES(?,?,?,?) ON CONFLICT(uri) DO UPDATE SET
 synced=excluded.synced,gaps=excluded.gaps,posts=excluded.posts WHERE excluded.synced>=snapshots.synced`, t.Root.URI, t.Synced, t.Gaps, raw)
	return err
}

func loadThread(ctx context.Context, db *sql.DB, uri string, progress report, opt scanOptions) (thread, error) {
	old, err := readSnapshot(ctx, db, uri)
	if err != nil {
		return thread{}, err
	}
	if opt.cached && !old.Snapshot {
		return thread{}, fmt.Errorf("no saved thread, run without --cached first")
	}
	if opt.cached && !opt.live {
		progress.update(fetch, 0, 0, fmt.Sprintf("%d cached replies", old.Cached))
		for _, r := range old.Replies {
			opt.publish(old.Root, r.Post)
		}
		return old, nil
	}
	if err = prepareThreads(ctx, db); err != nil {
		return thread{}, err
	}
	var t thread
	started := time.Now().Unix()
	if old.Snapshot && !opt.live {
		t, err = refreshThread(ctx, old, progress, opt)
	} else {
		t, err = crawl(ctx, db, uri, progress, true, opt)
	}
	if err != nil {
		return thread{}, err
	}
	t.Synced = started
	return t, saveSnapshot(ctx, db, t)
}

// Bluesky does not expose a per-thread change cursor. Check *all* known
// posts in batches, since new grandchildren do not change the root count.
// Only request child lists for changed parents or newly discovered branches.
func refreshThread(ctx context.Context, old thread, progress report, opt scanOptions) (thread, error) {
	ids := []string{old.Root.URI}
	prior := map[string]post{old.Root.URI: old.Root}
	children := map[string][]string{}
	for _, r := range old.Replies {
		ids = append(ids, r.Post.URI)
		prior[r.Post.URI] = r.Post
		children[r.ParentURI] = append(children[r.ParentURI], r.Post.URI)
	}
	current := map[string]post{}
	const batchSize, parallel = 25, 4
	for i := 0; i < len(ids); i += batchSize * parallel {
		end := min(len(ids), i+batchSize*parallel)
		batches := make([][]post, (end-i+batchSize-1)/batchSize)
		group, bctx := errgroup.WithContext(ctx)
		for n := range batches {
			start := i + n*batchSize
			q := url.Values{"uris": ids[start:min(start+batchSize, end)]}
			group.Go(func() error {
				var res struct{ Posts []post }
				if err := request(bctx, appView+"app.bsky.feed.getPosts?"+q.Encode(), "", nil, &res); err != nil {
					return err
				}
				if res.Posts == nil {
					return fmt.Errorf("incomplete post check")
				}
				batches[n] = res.Posts
				return nil
			})
		}
		if err := group.Wait(); err != nil {
			return thread{}, err
		}
		for _, batch := range batches {
			for _, p := range batch {
				if _, ok := prior[p.URI]; ok && strings.HasPrefix(p.Author.DID, "did:") {
					current[p.URI] = p
				}
			}
		}
		// The root may be last in the first response. Publish only validated
		// posts, without waiting for later batches or replaying stale snapshots.
		for _, id := range ids[i:end] {
			if p, ok := current[id]; ok {
				opt.publish(current[old.Root.URI], p)
			}
		}
		progress.update(fetch, end, len(ids), fmt.Sprintf("Checked %d / %d", end, len(ids)))
	}
	t := thread{Root: current[old.Root.URI]}
	if t.Root.URI == "" {
		return t, fmt.Errorf("post unavailable: %s", old.Root.URI)
	}
	queue := []post{t.Root}
	seen := map[string]bool{t.Root.URI: true}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		prev, exists := prior[parent.URI]
		changed := !exists || prev.ReplyCount != parent.ReplyCount || prev.CID != parent.CID
		var direct []post
		for _, uri := range children[parent.URI] {
			if p, ok := current[uri]; ok {
				direct = append(direct, p)
			} else {
				changed = true
			}
		}
		if changed && parent.ReplyCount > 0 {
			var res struct{ Thread branch }
			endpoint := appView + "app.bsky.feed.getPostThread?depth=1&parentHeight=0&uri=" + url.QueryEscape(parent.URI)
			if err := request(ctx, endpoint, "", nil, &res); err != nil {
				return thread{}, err
			}
			if res.Thread.Post.URI != parent.URI {
				return thread{}, fmt.Errorf("branch unavailable: %s", parent.URI)
			}
			direct = nil
			for _, child := range res.Thread.Replies {
				direct = append(direct, child.Post)
			}
		} else if parent.ReplyCount == 0 {
			direct = nil
		}
		if len(direct) < parent.ReplyCount {
			t.Gaps++
		}
		for _, p := range direct {
			if p.URI == "" || !strings.HasPrefix(p.Author.DID, "did:") {
				t.Gaps++
				continue
			}
			if seen[p.URI] {
				continue
			}
			seen[p.URI] = true
			if checked, ok := current[p.URI]; !ok || checked.CID != p.CID {
				opt.publish(t.Root, p)
			}
			if prev, ok := prior[p.URI]; ok && prev.CID == p.CID {
				t.Cached++
			}
			t.Replies = append(t.Replies, makeReply(p, parent))
			queue = append(queue, p)
		}
	}
	return t, nil
}
