package main

import (
	"context"
	"database/sql"

	"strings"
)

// The DID is the identity. The handle is only a display hint.
func safeAccounts(ctx context.Context, db *sql.DB, owner string, visit func(string, string)) error {
	rows, err := db.QueryContext(ctx, "SELECT subject,handle FROM safe_accounts WHERE owner=? ORDER BY handle,subject", owner)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var did, handle string
		if err := rows.Scan(&did, &handle); err != nil {
			return err
		}
		visit(did, handle)
	}
	return rows.Err()
}

func protectSafe(ctx context.Context, db *sql.DB, owner string, protected map[string]bool) error {
	return safeAccounts(ctx, db, owner, func(did, _ string) { protected[did] = true })
}

func (m *review) markSafe() {
	c := &m.list[m.pos]
	delete(m.selected, m.pos)
	c.safe = true
	if m.mode == modeDemo {
		m.flash("Safe for this demo only")
		return
	}
	if m.library == nil || m.accountDID == "" || !strings.HasPrefix(c.did, "did:") {
		m.flash("Safe for this review only · missing account identity")
		return
	}
	_, err := m.library.Exec("INSERT OR REPLACE INTO safe_accounts(owner,subject,handle) VALUES(?,?,?)", m.accountDID, c.did, c.handle)
	if err != nil {
		m.flash("Save failed · safe for this review only")
		return
	}
	m.flash("Added @" + clean(c.handle) + " to your safe list")
}
