package main

import (
	"database/sql"
	"fmt"
)

func loadPreferences(db *sql.DB, owner string) (map[string]string, error) {
	rows, err := db.Query("SELECT template,action FROM meme_preferences WHERE owner=?", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prefs := map[string]string{}
	for rows.Next() {
		var id, action string
		if err := rows.Scan(&id, &action); err != nil {
			return nil, err
		}
		prefs[id] = action
	}
	return prefs, rows.Err()
}

func (m *review) selectSuggestions() {
	m.selected = make(map[int]bool)
	for i, c := range m.list {
		if c.suggested() {
			m.selected[i] = true
		}
	}
}

func (m *review) imageAction(key string, pic *picture) {
	if pic == nil || len(pic.Data) == 0 {
		m.flash("No image available")
		return
	}
	if key == "s" {
		if pic.Group == "" {
			m.selectSimilar(pic)
			return
		}
		added := 0
		for _, i := range m.groups[pic.Group] {
			if !m.selected[i] {
				m.toggle(i)
				added++
			}
		}
		m.flash(fmt.Sprintf("%d newly selected", added))
		return
	}
	if pic.Group == "" {
		m.flash("No image group")
		return
	}
	action := "suggest"
	if key == "x" {
		action = "ignore"
	}
	if m.p.preferences[pic.Group] == action {
		action = ""
	}
	if m.library != nil && m.accountDID != "" {
		var err error
		if action == "" {
			_, err = m.library.Exec("DELETE FROM meme_preferences WHERE owner=? AND template=?", m.accountDID, pic.Group)
		} else {
			_, err = m.library.Exec("INSERT OR REPLACE INTO meme_preferences VALUES(?,?,?)", m.accountDID, pic.Group, action)
		}
		if err != nil {
			m.flash("Could not save preference")
			return
		}
	}
	if m.p.preferences == nil {
		m.p.preferences = map[string]string{}
	}
	m.p.preferences[pic.Group] = action
	// Preserve row and reply positions while a user is inspecting evidence.
	for _, idx := range m.groups[pic.Group] {
		c := &m.list[idx]
		old := c.suggested()
		for j, e := range c.items {
			c.items[j] = m.p.evaluate(e.reply, m.frequencies)
		}
		c.summarize()
		changed := old != c.suggested()
		clearIgnored := action == "ignore" && !c.suggested()
		if (changed || clearIgnored) && m.selected[idx] != c.suggested() {
			m.toggle(idx)
		}
	}
	m.scroll = 0
	if action == "" {
		action = "default"
	}
	if m.mode == modeDemo {
		action = "Demo only · " + action
	}
	m.flash(action + " · " + m.p.imageLabel(*pic))
}
