package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func recentThreads(ctx context.Context, db *sql.DB, owner, did string) ([]menuItem, error) {
	if err := prepareSnapshots(ctx, db); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT min(path),s.uri FROM review_sources r JOIN snapshots s ON s.uri=r.uri WHERE owner=? AND (?='' OR did=?) GROUP BY s.uri ORDER BY s.synced DESC", owner, did, did)
	if err != nil {
		return nil, err
	}
	var links [][2]string
	for rows.Next() {
		var path, uri string
		if err := rows.Scan(&path, &uri); err != nil {
			rows.Close()
			return nil, err
		}
		links = append(links, [2]string{path, uri})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []menuItem
	for _, l := range links {
		t, err := storedSnapshot(ctx, db, l[1])
		if err != nil {
			return nil, err
		}
		if !t.Snapshot || sourcePath("https://bsky.app"+l[0]) == "" {
			continue
		}
		out = append(out, menuItem{"@" + t.Root.Author.Handle + "  " + t.Root.Record.Text, fmt.Sprintf("%s · %d replies", time.Unix(t.Synced, 0).Format("02 Jan"), len(t.Replies)), "https://bsky.app" + l[0]})
	}
	return out, nil
}

func (m *desk) load(title string) tea.Cmd {
	if m.o.demo {
		switch title {
		case recent:
			t := demoReportThread()
			m.push(title, []menuItem{{"@" + t.Root.Author.Handle + "  " + t.Root.Record.Text, "8 replies", ""}}, "enter review   esc back")
		case library:
			pic := demoThread().Replies[2].Pictures[0]
			m.showMemes([]memeRow{{title: pic.Meme.Name, pic: pic}}, m.p.preferences)
		case history:
			m.showHistory(nil)
		case safety:
			m.push(title, nil, "Demo · changes last one review   esc back")
		}
		return nil
	}
	return m.work("Loading "+title, func(ctx context.Context) (deskApply, error) {
		if title == recent {
			db, err := cache()
			if err != nil {
				return nil, err
			}
			defer db.Close()
			items, err := recentThreads(ctx, db, "@"+m.handle, m.did)
			if err != nil {
				return nil, err
			}
			return func() { m.push(title, items, "enter review   esc back") }, nil
		}
		db, err := openMirror()
		if err != nil {
			return nil, err
		}
		defer db.Close()
		if title == history {
			runs, err := receipts(ctx, db, m.o.mode(), "@"+m.handle, m.did)
			if err != nil {
				return nil, err
			}
			return func() { m.showHistory(runs) }, nil
		}
		did := m.did
		if did == "" {
			if m.o.cached {
				c, e := cache()
				if e != nil {
					return nil, e
				}
				defer c.Close()
				if e = c.QueryRowContext(ctx, "SELECT DISTINCT did FROM review_sources WHERE owner=? GROUP BY owner HAVING count(DISTINCT did)=1", "@"+m.handle).Scan(&did); e != nil {
					return nil, fmt.Errorf("no unique cached account for @%s", m.handle)
				}
			} else {
				did, err = resolve(ctx, m.handle)
				if err != nil {
					return nil, err
				}
			}
		}
		if title == safety {
			var items []menuItem
			if err = safeAccounts(ctx, db, did, func(id, h string) { items = append(items, menuItem{"@" + h, id, id}) }); err != nil {
				return nil, err
			}
			return func() {
				m.did = did
				hint := "a add   enter remove   esc back"
				if m.o.cached {
					hint = "enter remove   esc back"
				}
				m.push(title, items, hint)
			}, nil
		}
		r := review{p: m.p, accountDID: did, library: db}
		if r.p.preferences, err = loadPreferences(db, did); err != nil {
			return nil, err
		}
		images, err := cache()
		if err != nil {
			return nil, err
		}
		defer images.Close()
		memes, keys, err := savedMemes(ctx, db, images, r.p)
		if err != nil {
			return nil, err
		}
		return func() { m.did = did; m.gallery.keys = keys; m.showMemes(memes, r.p.preferences) }, nil
	})
}

func (m *desk) showMemes(rows []memeRow, prefs map[string]string) {
	m.p.preferences = prefs
	m.memes = rows
	m.query = ""
	m.push(library, nil, "/ search   + good   - bad   0 reset   esc back")
	m.filterMemes()
	m.preparePreview()
}

func (m *desk) filterMemes() {
	p := m.page()
	p.rows = nil
	p.pos = 0
	for _, r := range m.memes {
		if !strings.Contains(strings.ToLower(r.title+" "+r.pic.Meme.Description), strings.ToLower(m.query)) {
			continue
		}
		label := map[string]string{"ignore": "GOOD", "suggest": "BAD", "": "—"}[m.p.memeRule(r.pic).Action]
		p.rows = append(p.rows, menuItem{r.title, label, r.pic.Group})
	}
}

func (m *desk) rate(key string, row menuItem) tea.Cmd {
	action, ok := map[string]string{"+": "ignore", "-": "suggest", "0": ""}[key]
	if !ok {
		return nil
	}
	r := review{p: m.p, accountDID: m.did}
	if !m.o.demo {
		db, err := openMirror()
		if err != nil {
			m.notice = err.Error()
			return nil
		}
		defer db.Close()
		r.library = db
	}
	r.setPreference(&picture{Group: row.value}, action)
	if r.feedback != "" {
		m.notice = r.feedback
		return nil
	}
	m.p.preferences = r.p.preferences
	pos := m.page().pos
	m.filterMemes()
	m.page().pos = pos
	return nil
}

func (m *desk) addSafe() tea.Cmd {
	m.ask("Protect a Bluesky handle", "", func(h string) tea.Cmd {
		h = strings.TrimPrefix(h, "@")
		if h == "" {
			return nil
		}
		m.input = nil
		return m.work("Resolving @"+h, func(ctx context.Context) (deskApply, error) {
			did, err := resolve(ctx, h)
			if err != nil {
				return nil, err
			}
			db, err := openMirror()
			if err != nil {
				return nil, err
			}
			defer db.Close()
			if _, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO safe_accounts(owner,subject,handle) VALUES(?,?,?)", m.did, did, h); err != nil {
				return nil, err
			}
			return func() {
				p := m.page()
				row := menuItem{"@" + h, did, did}
				for i, item := range p.rows {
					if item.value == did {
						p.rows[i] = row
						p.pos = i
						return
					}
				}
				p.rows = append(p.rows, row)
				p.pos = len(p.rows) - 1
			}, nil
		})
	})
	return nil
}

func (m *desk) removeSafe(row menuItem) tea.Cmd {
	m.verify("Remove "+row.label+" from your safe list?", func() tea.Cmd {
		db, err := openMirror()
		if err != nil {
			m.notice = err.Error()
			return nil
		}
		defer db.Close()
		if _, err = db.ExecContext(m.ctx, "DELETE FROM safe_accounts WHERE owner=? AND subject=?", m.did, row.value); err != nil {
			m.notice = err.Error()
			return nil
		}
		p := m.page()
		p.rows = append(p.rows[:p.pos], p.rows[p.pos+1:]...)
		p.pos = max(0, min(p.pos, len(p.rows)-1))
		return nil
	})
	return nil
}
