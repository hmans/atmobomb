package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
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

func safeCommand(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use: "safe [remove DID]", Short: "List protected accounts or remove one by DID",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || len(args) == 2 && args[0] == "remove" && strings.HasPrefix(args[1], "did:") {
				return nil
			}
			return fmt.Errorf("use atmobomb safe or atmobomb safe remove DID")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := config(o.path)
			if err != nil {
				return err
			}
			handle := o.handle(p)
			if handle == "" {
				return fmt.Errorf("set handle in atmobomb.toml or pass --account")
			}
			ctx := cmd.Context()
			owner, err := resolve(ctx, handle)
			if err != nil {
				return err
			}
			db, err := openMirror()
			if err != nil {
				return err
			}
			defer db.Close()
			if len(args) == 0 {
				return safeAccounts(ctx, db, owner, func(did, handle string) { fmt.Fprintf(cmd.OutOrStdout(), "@%s  %s\n", clean(handle), clean(did)) })
			}
			result, err := db.ExecContext(ctx, "DELETE FROM safe_accounts WHERE owner=? AND subject=?", owner, args[1])
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("DID not on this safe list")
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Removed from the safe list.")
			return nil
		},
	}
	return cmd
}
