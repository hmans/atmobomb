package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep the write history outside the disposable score cache.
func openMirror() (*sql.DB, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, "atmobomb")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return openDatabase(filepath.Join(dir, "accounts.db"))
}

func openDatabase(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS discoveries(
 owner TEXT, uri TEXT, signature TEXT, data BLOB NOT NULL, PRIMARY KEY(owner,uri,signature));
 CREATE TABLE IF NOT EXISTS category_ratings(
 owner TEXT, uri TEXT, category TEXT, rating TEXT NOT NULL, PRIMARY KEY(owner,uri,category));
 CREATE TABLE IF NOT EXISTS visual_vectors(
 model TEXT NOT NULL, dims INTEGER NOT NULL, digest TEXT NOT NULL,
 template TEXT NOT NULL,title TEXT NOT NULL,vector BLOB NOT NULL,
 PRIMARY KEY(model,dims,digest));
 CREATE TABLE IF NOT EXISTS meme_labels(
 digest TEXT PRIMARY KEY, fingerprint INTEGER NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS meme_preferences(
 owner TEXT NOT NULL, template TEXT NOT NULL, action TEXT NOT NULL CHECK(action IN ('suggest','ignore')),
 PRIMARY KEY(owner,template));
 CREATE TABLE IF NOT EXISTS memes(fingerprint INTEGER PRIMARY KEY, created INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS safe_accounts (
 owner TEXT NOT NULL, subject TEXT NOT NULL, handle TEXT NOT NULL, PRIMARY KEY(owner,subject));
 CREATE TABLE IF NOT EXISTS accounts (
   did TEXT PRIMARY KEY, head TEXT NOT NULL, follows BLOB NOT NULL, blocks BLOB NOT NULL
 );
 CREATE TABLE IF NOT EXISTS account_sync (
   did TEXT PRIMARY KEY, synced INTEGER NOT NULL
 );
 CREATE TABLE IF NOT EXISTS simulations (
   id INTEGER PRIMARY KEY, owner TEXT NOT NULL, did TEXT NOT NULL, thread TEXT NOT NULL,
   created INTEGER NOT NULL, ready INTEGER NOT NULL, skipped INTEGER NOT NULL,
   targets BLOB NOT NULL, undone INTEGER
 );
 CREATE TABLE IF NOT EXISTS block_history (
   id INTEGER PRIMARY KEY, account TEXT NOT NULL, subject TEXT NOT NULL,
   created_at TEXT NOT NULL, head TEXT NOT NULL, record_uri TEXT NOT NULL, record_cid TEXT NOT NULL
 );
 CREATE TABLE IF NOT EXISTS live_blocks (
 entry_id INTEGER PRIMARY KEY REFERENCES block_history(id), run_id INTEGER NOT NULL,
 thread TEXT NOT NULL, reason TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active'
 );
 CREATE INDEX IF NOT EXISTS live_run ON live_blocks(run_id);
 INSERT OR IGNORE INTO live_blocks(entry_id,run_id,thread,reason,status)
 SELECT id,id,'','',CASE WHEN record_uri='' OR record_cid='' THEN 'unverified' ELSE 'active' END
 FROM block_history WHERE id NOT IN (SELECT entry_id FROM live_blocks);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

const graphTTL = 6 * time.Hour

type graph struct {
	synced             int64
	head               string
	following, blocked []string
	protected          map[string]bool
}

func (g *graph) protect(ctx context.Context, db *sql.DB, did string) error {
	g.protected = map[string]bool{did: true}
	for _, ids := range [][]string{g.following, g.blocked} {
		for _, id := range ids {
			g.protected[id] = true
		}
	}
	return protectSafe(ctx, db, did, g.protected)
}

func (s sky) latest(ctx context.Context) (string, error) {
	var head struct{ CID string }
	if err := request(ctx, s.base+"com.atproto.sync.getLatestCommit?did="+url.QueryEscape(s.did), "", nil, &head); err != nil {
		return "", err
	}
	if head.CID == "" {
		return "", fmt.Errorf("missing commit")
	}
	return head.CID, nil
}

func loadGraph(ctx context.Context, db *sql.DB, did string) (graph, bool, error) {
	var g graph
	var f, b []byte
	err := db.QueryRowContext(ctx, `SELECT head,follows,blocks,coalesce(synced,0)
 FROM accounts LEFT JOIN account_sync USING(did) WHERE did=?`, did).Scan(&g.head, &f, &b, &g.synced)
	if err == sql.ErrNoRows {
		return graph{}, false, nil
	}
	if err != nil {
		return graph{}, false, err
	}
	if json.Unmarshal(f, &g.following) != nil || json.Unmarshal(b, &g.blocked) != nil || g.following == nil || g.blocked == nil {
		return graph{}, false, nil
	}
	return g, true, nil
}

type receipt struct{ URI, CID string }

// The first confirmed history row identifies the run across all batches.
type blockRun struct {
	id      int64
	thread  string
	reasons map[string]string
}

func (g graph) save(ctx context.Context, db *sql.DB, did string) error {
	return g.saveBatch(ctx, db, did, nil, nil, nil)
}

func (g graph) saveBatch(ctx context.Context, db *sql.DB, did string, added []string, results []receipt, run *blockRun) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if g.head != "" {
		f, _ := json.Marshal(g.following)
		b, _ := json.Marshal(g.blocked)
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO accounts(did,head,follows,blocks) VALUES(?,?,?,?)", did, g.head, f, b)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM accounts WHERE did=?", did)
	}
	if err != nil {
		return err
	}
	// A write-through updates the lists without extending their lifetime.
	if g.head == "" {
		_, err = tx.ExecContext(ctx, "DELETE FROM account_sync WHERE did=?", did)
	} else {
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO account_sync(did,synced) VALUES(?,?)", did, g.synced)
	}
	if err != nil {
		return err
	}
	when := time.Now().UTC().Format(time.RFC3339Nano)
	for i, subject := range added {
		var r receipt
		if len(results) == len(added) {
			r = results[i]
		}
		row, err := tx.ExecContext(ctx, "INSERT INTO block_history(account,subject,created_at,head,record_uri,record_cid) VALUES(?,?,?,?,?,?)", did, subject, when, g.head, r.URI, r.CID)
		if err != nil {
			return err
		}
		id, err := row.LastInsertId()
		if err != nil {
			return err
		}
		if run.id == 0 {
			run.id = id
		}
		status := "active"
		if _, ok := blockKey(did, r.URI); !ok || r.CID == "" {
			status = "unverified"
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO live_blocks(entry_id,run_id,thread,reason,status) VALUES(?,?,?,?,?)", id, run.id, run.thread, run.reasons[subject], status); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type syncMode int

const (
	forReview syncMode = iota
	beforeBlock
	forceSync
)

func (s sky) snapshot(ctx context.Context, db *sql.DB, mode syncMode, progress report) (graph, error) {
	g, hit, err := loadGraph(ctx, db, s.did)
	if err != nil {
		return graph{}, err
	}
	age := time.Since(time.Unix(g.synced, 0))
	fresh := hit && age >= 0 && age < graphTTL && mode != forceSync
	if fresh && mode == forReview {
		progress.update(follows, 0, 0, fmt.Sprintf("%d cached", len(g.following)))
		progress.update(blocks, 0, 0, fmt.Sprintf("%d cached", len(g.blocked)))
		err = g.protect(ctx, db, s.did)
		return g, err
	}
	// Only publish paginated lists if the repository stayed stable. Before
	// writes, always fetch follows and use the verified head for swapCommit.
	for attempt := 0; attempt < 2; attempt++ {
		head, err := s.latest(ctx)
		if err != nil {
			return graph{}, err
		}
		// Older databases have no sync time. An identical commit verifies both lists.
		if hit && g.synced == 0 && g.head == head && mode == forReview {
			g.synced = time.Now().Unix()
		} else {
			g.following, err = s.records(ctx, "follow", follows, progress)
			if err != nil {
				return graph{}, err
			}
			if fresh {
				progress.update(blocks, 0, 0, fmt.Sprintf("%d cached", len(g.blocked)))
			} else {
				g.blocked, err = s.records(ctx, "block", blocks, progress)
				if err != nil {
					return graph{}, err
				}
				g.synced = time.Now().Unix()
			}
			end, err := s.latest(ctx)
			if err != nil {
				return graph{}, err
			}
			if end != head {
				continue
			}
		}
		g.head = head
		if err = g.save(ctx, db, s.did); err != nil {
			return graph{}, err
		}
		err = g.protect(ctx, db, s.did)
		return g, err
	}
	return graph{}, fmt.Errorf("account changed during sync, retry the scan")
}

func (s sky) records(ctx context.Context, kind string, stage int, progress report) ([]string, error) {
	ids := []string{}
	progress.update(stage, 0, 0, "Reading records")
	collection := "app.bsky.graph." + kind
	q := url.Values{"repo": {s.did}, "collection": {collection}, "limit": {"100"}}
	seen := map[string]bool{}
	for {
		var page struct {
			Cursor  string
			Records []struct {
				Value struct {
					Subject string
					Type    string `json:"$type"`
				}
			}
		}
		if err := request(ctx, s.base+"com.atproto.repo.listRecords?"+q.Encode(), "", nil, &page); err != nil {
			return nil, err
		}
		if page.Records == nil || seen[page.Cursor] {
			return nil, fmt.Errorf("incomplete %s data", kind)
		}
		for _, r := range page.Records {
			if r.Value.Type != collection || !strings.HasPrefix(r.Value.Subject, "did:") {
				return nil, fmt.Errorf("invalid %s record", kind)
			}
			ids = append(ids, r.Value.Subject)
		}
		progress.update(stage, len(ids), 0, fmt.Sprintf("%d synced", len(ids)))
		if page.Cursor == "" {
			return ids, nil
		}
		seen[page.Cursor] = true
		q.Set("cursor", page.Cursor)
	}
}
