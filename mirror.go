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
	dir = filepath.Join(dir, "atombomb")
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
 CREATE TABLE IF NOT EXISTS block_history (
   id INTEGER PRIMARY KEY, account TEXT NOT NULL, subject TEXT NOT NULL,
   created_at TEXT NOT NULL, head TEXT NOT NULL, record_uri TEXT NOT NULL, record_cid TEXT NOT NULL
 );`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type graph struct {
	head               string
	following, blocked []string
	protected          map[string]bool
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

func loadGraph(ctx context.Context, db *sql.DB, did, head string) (graph, bool, error) {
	var f, b []byte
	err := db.QueryRowContext(ctx, "SELECT follows,blocks FROM accounts WHERE did=? AND head=?", did, head).Scan(&f, &b)
	g := graph{head: head}
	if err == sql.ErrNoRows {
		return g, false, nil
	}
	if err != nil {
		return g, false, err
	}
	if json.Unmarshal(f, &g.following) != nil || json.Unmarshal(b, &g.blocked) != nil || g.following == nil || g.blocked == nil {
		return graph{head: head}, false, nil
	}
	return g, true, nil
}

type receipt struct{ URI, CID string }

func (g graph) save(ctx context.Context, db *sql.DB, did string, added []string, results []receipt) error {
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
	when := time.Now().UTC().Format(time.RFC3339Nano)
	for i, subject := range added {
		var r receipt
		if len(results) == len(added) {
			r = results[i]
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO block_history(account,subject,created_at,head,record_uri,record_cid) VALUES(?,?,?,?,?,?)", did, subject, when, g.head, r.URI, r.CID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A cursor is not a snapshot. Only publish lists if the head stayed
// unchanged across all pages. Always fetch follows again before writes.
func (s sky) snapshot(ctx context.Context, db *sql.DB, beforeWrite bool, progress report) (graph, error) {
	for attempt := 0; attempt < 2; attempt++ {
		head, err := s.latest(ctx)
		if err != nil {
			return graph{}, err
		}
		g, hit, err := loadGraph(ctx, db, s.did, head)
		if err != nil {
			return graph{}, err
		}
		if !hit || beforeWrite {
			g.following, err = s.records(ctx, "follow", follows, progress)
			if err != nil {
				return graph{}, err
			}
		} else {
			progress.update(follows, 0, 0, fmt.Sprintf("%d cached", len(g.following)))
		}
		if !hit {
			g.blocked, err = s.records(ctx, "block", blocks, progress)
			if err != nil {
				return graph{}, err
			}
		} else {
			progress.update(blocks, 0, 0, fmt.Sprintf("%d cached", len(g.blocked)))
		}
		if !hit || beforeWrite {
			end, err := s.latest(ctx)
			if err != nil {
				return graph{}, err
			}
			if end != head {
				continue
			}
			if err = g.save(ctx, db, s.did, nil, nil); err != nil {
				return graph{}, err
			}
		}
		g.protected = map[string]bool{s.did: true}
		for _, ids := range [][]string{g.following, g.blocked} {
			for _, id := range ids {
				g.protected[id] = true
			}
		}
		if err := protectSafe(ctx, db, s.did, g.protected); err != nil {
			return graph{}, err
		}
		return g, nil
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
