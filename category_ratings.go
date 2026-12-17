package main

import (
	"fmt"
	"slices"
)

func (m *review) loadRatings(owner string) error {
	m.p.categories = slices.Clone(m.p.categories)
	if len(m.p.categories) == 0 || m.library == nil || owner == "" || m.root.URI == "" || m.mode == modeDemo {
		return nil
	}
	rows, err := m.library.Query("SELECT category,rating FROM category_ratings WHERE owner=? AND uri=?", owner, m.root.URI)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, rating string
		if err := rows.Scan(&id, &rating); err != nil {
			return err
		}
		for i, c := range m.p.categories {
			if c.ID == id {
				m.p.categories[i].Rating = rating
			}
		}
	}
	return rows.Err()
}

func (m *review) rateCategory(key string) {
	if len(m.stats.rows) == 0 {
		return
	}
	row := m.stats.rows[m.reportPos]
	if row.section != categorySection {
		return
	}
	rating := map[string]string{"+": "good", "-": "bad", "0": "neutral"}[key]
	for i, cat := range m.p.categories {
		if cat.ID != row.key {
			continue
		}
		if m.mode != modeDemo && m.library != nil && m.accountDID != "" && m.root.URI != "" {
			_, err := m.library.Exec("INSERT OR REPLACE INTO category_ratings VALUES(?,?,?,?)", m.accountDID, m.root.URI, cat.ID, rating)
			if err != nil {
				m.stats.notice = "Could not save category rating"
				return
			}
		}
		m.p.categories[i].Rating = rating
		// Keep other matches, safe accounts and individual choices intact.
		filtered := !m.includeAll && len(m.hidden) > 0
		if m.selected == nil {
			m.selected = map[int]bool{}
		}
		if filtered {
			m.toggleAllAccounts()
		}
		for j := range m.list {
			c := &m.list[j]
			wasSuggested := c.suggested()
			for k, e := range c.items {
				c.items[k] = m.p.evaluate(e.reply, m.frequencies)
			}
			c.rankReplies()
			if c.safe {
				delete(m.selected, j)
			} else if !m.manual[c.did] && wasSuggested != c.suggested() && m.selected[j] == wasSuggested {
				if c.suggested() {
					m.selected[j] = true
				} else {
					delete(m.selected, j)
				}
			}
		}
		m.regroup()
		if filtered {
			m.toggleAllAccounts()
		} else {
			m.indexMemes(m.memeStatus)
		}
		m.groupPos, m.member, m.item = 0, 0, 0
		m.openReport()
		for idx, r := range m.stats.rows {
			if r.section == categorySection && r.key == cat.ID {
				m.reportPos = idx
				break
			}
		}
		m.stats.notice = fmt.Sprintf("%d selected", len(m.selected))
		return
	}
}
