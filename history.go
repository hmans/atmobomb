package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Simulations are local receipts. They never enter accounts or block_history.
func saveSimulation(db *sql.DB, did, owner, thread string, p *simulation) (int64, error) {
	data, err := json.Marshal(p.targets)
	if err != nil {
		return 0, err
	}
	result, err := db.Exec(`INSERT INTO simulations(owner,did,thread,created,ready,skipped,targets)
 VALUES(?,?,?,unixepoch(),?,?,?)`, owner, did, thread, p.ready, len(p.targets)-p.ready, data)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func undoSimulation(db *sql.DB, owner string, id int64) (int64, error) {
	var undone int64
	err := db.QueryRow(`UPDATE simulations SET undone=unixepoch() WHERE id=(
 SELECT id FROM simulations WHERE owner=? AND undone IS NULL AND (?=0 OR id=?) ORDER BY id DESC LIMIT 1
 ) RETURNING id`, owner, id, id).Scan(&undone)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("no matching active dry run")
	}
	return undone, err
}

type blockReceipt struct {
	id                     int64
	label, summary, thread string
	entries                []liveEntry
	rows                   []menuItem
	active                 int
}

func receipts(ctx context.Context, db *sql.DB, mode, owner, did string) ([]blockReceipt, error) {
	var runs []blockReceipt
	if mode == modeLive {
		entries, err := liveEntries(ctx, db, did, 0, false)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if len(runs) == 0 || runs[len(runs)-1].id != e.run {
				runs = append(runs, blockReceipt{id: e.run, label: fmt.Sprintf("#%d  %s", e.run, e.created), thread: e.thread})
			}
			r := &runs[len(runs)-1]
			if e.status == "active" {
				r.active++
			}
			r.entries = append(r.entries, e)
			r.rows = append(r.rows, menuItem{e.subject, e.status, e.reason})
			r.summary = fmt.Sprintf("%d active / %d", r.active, len(r.entries))
		}
		return runs, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT id,created,thread,ready,skipped,undone IS NOT NULL,targets FROM simulations WHERE owner=? ORDER BY id DESC", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r blockReceipt
		var stamp int64
		var ready, skipped int
		var undone bool
		var raw []byte
		if err := rows.Scan(&r.id, &stamp, &r.thread, &ready, &skipped, &undone, &raw); err != nil {
			return nil, err
		}
		status := "DRY RUN"
		r.active = 1
		if undone {
			status = "UNDONE"
			r.active = 0
		}
		r.label = fmt.Sprintf("#%d  %s  %s", r.id, time.Unix(stamp, 0).Format("02 Jan 15:04"), status)
		r.summary = fmt.Sprintf("%d simulated · %d skipped", ready, skipped)
		var targets []simulationTarget
		if err := json.Unmarshal(raw, &targets); err != nil {
			return nil, err
		}
		for _, t := range targets {
			label := t.DID
			if t.Handle != "" {
				label = "@" + strings.TrimPrefix(t.Handle, "@")
			}
			r.rows = append(r.rows, menuItem{label, cmp.Or(t.Skip, status), t.DID + "  " + t.Reason})
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

func (m *desk) inspect(r blockReceipt) {
	hint := "esc back"
	if m.o.mode() == modeLive {
		hint = "u undo this block   esc back"
	}
	m.push(fmt.Sprintf("Run #%d", r.id), r.rows, hint)
}

func (m *desk) undo(r blockReceipt, index int) tea.Cmd {
	if m.o.demo || r.active == 0 {
		m.notice = "Nothing to undo"
		return nil
	}
	question := fmt.Sprintf("Mark dry run #%d undone locally?", r.id)
	var targets []liveEntry
	if m.o.mode() == modeLive {
		for i, e := range r.entries {
			if (index < 0 || index == i) && e.status == "active" {
				targets = append(targets, e)
			}
		}
		if len(targets) == 0 {
			m.notice = "No active block"
			return nil
		}
		question = fmt.Sprintf("Remove %d live blocks from run #%d as @%s?", len(targets), r.id, m.handle)
		if len(targets) == 1 {
			question = fmt.Sprintf("Remove the live block on %s as @%s?", targets[0].subject, m.handle)
		}
	} else if index >= 0 {
		return nil
	}
	m.verify(question, func() tea.Cmd {
		return m.work("Undoing blocks", func(ctx context.Context) (deskApply, error) {
			db, err := openMirror()
			if err != nil {
				return nil, err
			}
			defer db.Close()
			note := "Dry run marked undone"
			if m.o.mode() == modeDry {
				_, err = undoSimulation(db, "@"+m.handle, r.id)
			} else {
				var l loginData
				l, err = currentLogin()
				if err != nil {
					return nil, err
				}
				if string(l.Session.AccountDID) != m.did {
					return nil, fmt.Errorf("login changed")
				}
				s, e := account(ctx, m.handle)
				if e != nil {
					return nil, e
				}
				if e = l.check(s); e != nil {
					return nil, e
				}
				active, e := liveEntries(ctx, db, m.did, r.id, true)
				if e != nil {
					return nil, e
				}
				allowed := map[liveEntry]bool{}
				for _, a := range active {
					allowed[a] = true
				}
				for _, target := range targets {
					if !allowed[target] {
						return nil, fmt.Errorf("history changed, reopen this run")
					}
				}
				var n, skipped int
				n, skipped, err = s.undoBlocks(ctx, db, l, targets)
				note = fmt.Sprintf("%d removed · %d skipped", n, skipped)
			}
			runs, e := receipts(ctx, db, m.o.mode(), "@"+m.handle, m.did)
			if e != nil {
				return nil, e
			}
			return func() { m.home(); m.showHistory(runs); m.notice = note }, err
		})
	})
	return nil
}

func (m *desk) showHistory(runs []blockReceipt) {
	m.runs = runs
	var rows []menuItem
	for _, r := range runs {
		rows = append(rows, menuItem{r.label, r.summary, r.thread})
	}
	m.push(history, rows, "enter inspect   u undo run   esc back")
}
