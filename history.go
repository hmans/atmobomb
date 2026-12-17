package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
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

func historyCommand(o *options, undo bool) *cobra.Command {
	cmd := &cobra.Command{Use: "history [ID]", Short: "List dry runs or use --live for confirmed blocks", Args: cobra.MaximumNArgs(1)}
	if undo {
		cmd.Use = "undo [ID]"
		cmd.Short = "Undo a dry run or use --live to remove confirmed blocks"
	}
	liveHelp := "show confirmed Bluesky blocks for the signed-in account"
	if undo {
		liveHelp = "confirm removal of matching public blocks (default: latest active live run)"
	}
	live := cmd.Flags().Bool("live", false, liveHelp)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var id int64
		var err error
		if len(args) > 0 {
			id, err = strconv.ParseInt(args[0], 10, 64)
			if err != nil || id < 1 {
				return fmt.Errorf("expected a positive run ID")
			}
		}
		if *live {
			return liveCommand(cmd, o, undo, id)
		}
		p, err := config(o.path)
		if err != nil {
			return err
		}
		handle := o.handle(p)
		if handle == "" {
			return fmt.Errorf("set handle in atmobomb.toml or pass --account")
		}
		owner := "@" + strings.TrimPrefix(handle, "@")
		db, err := openMirror()
		if err != nil {
			return err
		}
		defer db.Close()
		if undo {
			n, err := undoSimulation(db, owner, id)
			if err != nil {
				return err
			}
			cmd.Printf("Dry run #%d marked undone. No Bluesky changes.\n", n)
			return nil
		}
		return printHistory(cmd, db, owner, id)
	}
	return cmd
}

func printHistory(cmd *cobra.Command, db *sql.DB, owner string, id int64) error {
	rows, err := db.Query(`SELECT id,created,thread,ready,skipped,undone IS NOT NULL,
 CASE WHEN ?!=0 THEN targets END,did FROM simulations WHERE owner=? AND (?=0 OR id=?) ORDER BY id DESC`, id, owner, id, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		found = true
		var n, stamp int64
		var thread, did string
		var ready, skipped int
		var undone bool
		var data []byte
		if err := rows.Scan(&n, &stamp, &thread, &ready, &skipped, &undone, &data, &did); err != nil {
			return err
		}
		status := "DRY RUN"
		if undone {
			status = "UNDONE"
		}
		cmd.Printf("#%d  %s  %s  %d simulated · %d skipped  %s\n", n, time.Unix(stamp, 0).Format("2006-01-02 15:04"), status, ready, skipped, clean(thread))
		if id == 0 {
			continue
		}
		cmd.Printf("  %s  %s\n", clean(owner), clean(did))
		var targets []simulationTarget
		if err := json.Unmarshal(data, &targets); err != nil {
			return err
		}
		for _, t := range targets {
			state := t.Skip
			if state == "" {
				state = "Simulated"
			}
			cmd.Printf("  %-16s @%s  %s  %s\n", clean(state), clean(t.Handle), clean(t.DID), clean(t.Reason))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		if id != 0 {
			return fmt.Errorf("dry run not found")
		}
		cmd.Println("No dry runs yet.")
	}
	return nil
}
