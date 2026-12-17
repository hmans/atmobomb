package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

const blockCollection = "app.bsky.graph.block"

type liveEntry struct {
	id, run                                            int64
	subject, uri, cid, thread, reason, status, created string
}

func liveEntries(ctx context.Context, db *sql.DB, did string, id int64, undo bool) ([]liveEntry, error) {
	if undo && id == 0 {
		err := db.QueryRowContext(ctx, `SELECT coalesce(max(run_id),0) FROM live_blocks JOIN block_history ON entry_id=id WHERE account=? AND status='active'`, did).Scan(&id)
		if err != nil || id == 0 {
			return nil, err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT entry_id,run_id,subject,record_uri,record_cid,thread,reason,status,created_at
 FROM live_blocks JOIN block_history ON entry_id=id
 WHERE account=? AND (?=0 OR run_id=?) AND (NOT ? OR status='active')
 ORDER BY run_id DESC,entry_id`, did, id, id, undo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []liveEntry
	for rows.Next() {
		var e liveEntry
		if err := rows.Scan(&e.id, &e.run, &e.subject, &e.uri, &e.cid, &e.thread, &e.reason, &e.status, &e.created); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func blockKey(did, uri string) (string, bool) {
	key, ok := strings.CutPrefix(uri, "at://"+did+"/"+blockCollection+"/")
	if !ok {
		return "", false
	}
	_, err := syntax.ParseRecordKey(key)
	return key, err == nil
}

// Never search by subject. A new block for the same DID belongs to its creator.
func (s sky) verifyBlock(ctx context.Context, e liveEntry) (key, status string, err error) {
	key, ok := blockKey(s.did, e.uri)
	if !ok || e.cid == "" || !strings.HasPrefix(e.subject, "did:") {
		return "", "unverified", nil
	}
	q := url.Values{"repo": {s.did}, "collection": {blockCollection}, "rkey": {key}}
	var current struct {
		URI, CID string
		Value    struct {
			Type    string `json:"$type"`
			Subject string
		}
	}
	err = request(ctx, s.base+"com.atproto.repo.getRecord?"+q.Encode(), "", nil, &current)
	if errors.Is(err, errRecordNotFound) {
		return "", "missing", nil
	}
	if err != nil {
		return "", "", err
	}
	if current.URI == "" || current.CID == "" || current.Value.Type == "" || current.Value.Subject == "" {
		return "", "", fmt.Errorf("incomplete block record")
	}
	if current.URI != e.uri || current.CID != e.cid || current.Value.Type != blockCollection || current.Value.Subject != e.subject {
		return "", "changed", nil
	}
	return key, "", nil
}

func (s sky) undoBlocks(ctx context.Context, db *sql.DB, login loginData, entries []liveEntry) (removed, skipped int, err error) {
	do, err := s.writer(ctx, &login, "com.atproto.repo.deleteRecord")
	if err != nil {
		return 0, 0, err
	}
	for _, e := range entries {
		key, status, err := s.verifyBlock(ctx, e)
		if err != nil {
			return removed, skipped, err
		}
		if status == "" {
			// swapRecord closes the race between the public read and the signed delete.
			body := obj{"repo": s.did, "collection": blockCollection, "rkey": key, "swapRecord": e.cid}
			var result obj
			if err = sendRequest(ctx, s.base+"com.atproto.repo.deleteRecord", "", body, &result, do); err != nil {
				return removed, skipped, err
			}
			status = "undone"
			removed++
		} else {
			skipped++
		}
		if err = recordUndo(context.WithoutCancel(ctx), db, s.did, e, status); err != nil {
			return removed, skipped, err
		}
		if login.saveErr != nil {
			return removed, skipped, login.saveErr
		}
	}
	return removed, skipped, nil
}

func recordUndo(ctx context.Context, db *sql.DB, did string, e liveEntry, status string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE live_blocks SET status=? WHERE entry_id=? AND status='active'", status, e.id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if status == "undone" {
		var raw []byte
		err = tx.QueryRowContext(ctx, "SELECT blocks FROM accounts WHERE did=?", did).Scan(&raw)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			var blocked []string
			if err = json.Unmarshal(raw, &blocked); err != nil {
				return err
			}
			if i := slices.Index(blocked, e.subject); i >= 0 {
				blocked = slices.Delete(blocked, i, i+1)
				raw, _ = json.Marshal(blocked)
				if _, err = tx.ExecContext(ctx, "UPDATE accounts SET blocks=? WHERE did=?", raw, did); err != nil {
					return err
				}
			}
		}
	}
	if status != "undone" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM account_sync WHERE did=?", did); err != nil {
			return err
		}
	}
	return tx.Commit()
}
