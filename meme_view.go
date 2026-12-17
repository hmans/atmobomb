package main

import (
	"fmt"
	"sort"

	"github.com/charmbracelet/x/ansi"
)

type imageRef struct{ account, reply, index int }
type memeRow struct {
	title    string
	members  []imageRef
	accounts []int
}

func (m *review) indexMemes(status string) {
	m.memeStatus = status
	m.groups = map[string][]int{}
	m.frequencies = map[string]int{}
	byID := map[string]int{}

	for i, c := range m.list {
		for j, r := range c.items {
			for k, pic := range r.Pictures {
				if pic.Group == "" {
					continue
				}

				idx, ok := byID[pic.Group]
				if !ok {
					idx = len(m.memes)
					byID[pic.Group] = idx
					m.memes = append(m.memes, memeRow{title: m.p.imageLabel(pic)})
				}
				row := &m.memes[idx]
				row.members = append(row.members, imageRef{i, j, k})
				if len(row.accounts) == 0 || row.accounts[len(row.accounts)-1] != i {
					row.accounts = append(row.accounts, i)
				}
			}
		}
	}
	for _, row := range m.memes {
		ref := row.members[0]
		group := m.list[ref.account].items[ref.reply].Pictures[ref.index].Group
		m.groups[group] = row.accounts
		m.frequencies[group] = len(row.members)
	}
	sort.SliceStable(m.memes, func(i, j int) bool { return len(m.memes[i].members) > len(m.memes[j].members) })
}

func (m review) marked(row memeRow) int {
	n := 0
	for _, idx := range row.accounts {
		if m.selected[idx] {
			n++
		}
	}
	return n
}

func (m *review) memeKey(key string) {
	row := m.memes[m.groupPos]
	ref := row.members[m.member]
	switch key {
	case "up", "k":
		m.groupPos = max(0, m.groupPos-1)
		m.member = 0
	case "down", "j":
		m.groupPos = min(len(m.memes)-1, m.groupPos+1)
		m.member = 0
	case "left", "h":
		m.member = (m.member + len(row.members) - 1) % len(row.members)
	case "right", "l":
		m.member = (m.member + 1) % len(row.members)
	case "tab", "esc":
		m.showMemes = false
	case "enter", "i":
		m.pos, m.item, m.imageIndex = ref.account, ref.reply, ref.index
		m.scroll = 0
		if key == "i" {
			m.pictureView = true
			m.feedback = ""
			m.refreshPhoto()
		} else {
			m.showMemes = false
		}
	case "space", " ":
		selectAll := m.marked(row) != len(row.accounts)
		for _, idx := range row.accounts {
			if m.selected[idx] != selectAll {
				m.toggle(idx)
			}
		}
	case "n":
		m.selected = nil
	case "$":
		m.costs = m.meter != nil
	case "b":
		m.openManifest()
	}
}

func (m review) memePanel(w int) []string {
	row := m.memes[m.groupPos]
	ref := row.members[m.member]
	c := m.list[ref.account]
	r := c.items[ref.reply]
	r.Pictures = r.Pictures[ref.index : ref.index+1]
	rows := []string{m.heading(), gold.Render(fmt.Sprintf("MEMES  %d/%d", m.groupPos+1, len(m.memes))) + "  " + muted.Render(m.memeStatus)}
	height := max(2, (m.h-6)/2)
	count := min(len(m.memes), m.h-height-6)
	height = m.h - count - 6
	start := max(0, min(m.groupPos-count/2, len(m.memes)-count))
	for i := start; i < start+count; i++ {
		g := m.memes[i]
		unit := "users"
		if len(g.accounts) == 1 {
			unit = "user"
		}
		suffix := fmt.Sprintf("  ×%d  %d %s", len(g.members), len(g.accounts), unit)
		if n := m.marked(g); n > 0 {
			suffix = fmt.Sprintf("  ×%d  ✓ %d/%d", len(g.members), n, len(g.accounts))
		}
		prefix := "  "
		if i == m.groupPos {
			prefix = "❯ "
		}
		line := prefix + fit(g.title, w-2-ansi.StringWidth(suffix)) + suffix
		if i == m.groupPos {
			line = focus.Render(line)
		}
		rows = append(rows, line)
	}
	rows = append(rows, ruleLine(w))
	label := fmt.Sprintf("← %d/%d →  @%s", m.member+1, len(row.members), clean(c.handle))
	caption := r.Pictures[0].Meme.Description
	if caption == row.title {
		caption = ""
	}
	rows = append(rows, m.inlinePictures(r, w, height, label, caption)...)
	if w < 54 {
		return m.footer(rows, "↑↓ group  ←→ image  ↵ post", "tab list  space mark  b review")
	}
	return m.footer(rows, "↑↓ group  ←→ image  i enlarge  enter post  tab accounts", "space toggle group  n clear  $ costs  b review  q quit")
}
