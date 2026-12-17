package main

import "database/sql"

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
		if !c.safe && c.suggested() {
			m.selected[i] = true
		}
	}
}

func (m *review) setPreference(pic *picture, action string) {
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
	// A previously ignored meme can bring accounts back into this review.
	if m.p.memeRule(*pic).Action != "ignore" && len(m.hidden) > 0 {
		keep := m.hidden[:0]
		for _, c := range m.hidden {
			match := false
			for _, r := range c.items {
				for _, image := range r.Pictures {
					if image.Group == pic.Group {
						match = true
					}
				}
			}
			if match {
				m.list = append(m.list, c)
			} else {
				keep = append(keep, c)
			}
		}
		if len(keep) != len(m.hidden) {
			m.hidden = keep
			m.indexMemes(m.memeStatus)
			for i, row := range m.memes {
				if row.pic.Group == pic.Group {
					m.groupPos = i
					m.member = 0
					break
				}
			}
		}
	}
	// Recompute the reasons for all accounts that used this template.
	for _, idx := range m.groups[pic.Group] {
		c := &m.list[idx]
		old := c.suggested()
		for j, e := range c.items {
			c.items[j] = m.p.evaluate(e.reply, m.frequencies)
		}
		c.summarize()
		changed := old != c.suggested() || action == "suggest"
		clearIgnored := action == "ignore" && !c.suggested()
		if !c.safe && !m.manual[c.did] && (changed || clearIgnored) && m.selected[idx] != c.suggested() {
			m.flipSelection(idx)
		}
	}
	m.scoreImages()
	if len(m.list) > 0 {
		m.regroup()
	}
	m.scroll = 0
	m.feedback = ""
	if m.mode == modeDemo {
		m.flash("Demo · rating not saved")
	}
}

// Selection, cursor and meme references use row indices. Move them with
// their accounts when ratings change the score order.
func (m *review) regroup() {
	old := map[string]int{}
	for i, c := range m.list {
		old[c.did] = i
	}
	rankAccounts(m.list)
	moved := make([]int, len(m.list))
	selected := map[int]bool{}
	for i, c := range m.list {
		prev := old[c.did]
		moved[prev] = i
		if m.selected[prev] {
			selected[i] = true
		}
	}
	m.pos = moved[m.pos]
	m.selected = selected
	for _, row := range m.memes {
		for j, idx := range row.accounts {
			row.accounts[j] = moved[idx]
		}
		for j, ref := range row.members {
			row.members[j].account = moved[ref.account]
		}
	}
}
