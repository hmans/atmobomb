package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"github.com/spf13/cobra"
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

func liveCommand(cmd *cobra.Command, o *options, undo bool, id int64) error {
	ctx := cmd.Context()
	login, err := currentLogin()
	if err != nil {
		return err
	}
	did := string(login.Session.AccountDID)
	db, err := openMirror()
	if err != nil {
		return err
	}
	defer db.Close()
	entries, err := liveEntries(ctx, db, did, id, undo)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		if undo || id != 0 {
			return fmt.Errorf("no matching live blocks for @%s", clean(login.Handle))
		}
		cmd.Println("No live blocks yet.")
		return nil
	}
	if !undo {
		for len(entries) > 0 {
			first := entries[0]
			n, active := 0, 0
			for n < len(entries) && entries[n].run == first.run {
				if entries[n].status == "active" {
					active++
				}
				n++
			}
			cmd.Printf("LIVE #%d  %s  @%s  %d created · %d eligible for undo  %s\n", first.run, clean(first.created), clean(login.Handle), n, active, clean(first.thread))
			if id != 0 {
				for _, e := range entries[:n] {
					cmd.Printf("  %-12s  %s  %s\n", clean(e.status), clean(e.subject), clean(e.reason))
				}
			}
			entries = entries[n:]
		}
		return nil
	}
	p, err := config(o.path)
	if err != nil {
		return err
	}
	handle := o.handle(p)
	if handle == "" {
		handle = login.Handle
	}
	s, err := account(ctx, handle)
	if err != nil {
		return err
	}
	if err = login.check(s); err != nil {
		return err
	}
	first := entries[0]
	cmd.Printf("LIVE #%d · @%s · %s\n%s\n", first.run, clean(strings.TrimPrefix(handle, "@")), clean(first.created), clean(first.thread))
	cmd.Printf("Remove up to %d matching blocks on Bluesky? [y/N] ", len(entries))
	input, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(input))
	if err != nil || (answer != "y" && answer != "yes") {
		cmd.Println("Cancelled.")
		return nil
	}
	removed, skipped, err := s.undoBlocks(ctx, db, login, entries)
	cmd.Printf("%d removed · %d skipped\n", removed, skipped)
	if err != nil {
		return fmt.Errorf("undo stopped for run #%d. Check atmobomb history --live %d: %w", first.run, first.run, err)
	}
	return nil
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
			if err = sendRequest(ctx, s.base+"com.atproto.repo.deleteRecord", "", body, &result, nil, do); err != nil {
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
