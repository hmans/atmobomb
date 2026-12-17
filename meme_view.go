package main

import (
	"fmt"
	"sort"

	"github.com/charmbracelet/x/ansi"
)

type imageRef struct{ account, reply, index int }
type memeRow struct {
	title    string
	pic      picture
	preview  []picture
	members  []imageRef
	accounts []int
}

func (m *review) indexMemes(status string) {
	m.memes = nil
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
					m.memes = append(m.memes, memeRow{title: m.p.imageLabel(pic), pic: pic})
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
		m.groups[row.pic.Group] = row.accounts
		m.frequencies[row.pic.Group] = len(row.members)
	}
	sort.SliceStable(m.memes, func(i, j int) bool { return len(m.memes[i].members) > len(m.memes[j].members) })
	add := func(pic picture) {
		if _, ok := byID[pic.Group]; ok || pic.Group == "" {
			return
		}
		byID[pic.Group] = len(m.memes)
		title := pic.Meme.title()
		if title == "" {
			title = m.p.imageLabel(pic)
		}
		m.memes = append(m.memes, memeRow{title: title, pic: pic, preview: []picture{pic}})
	}
	for _, c := range m.hidden {
		for _, r := range c.items {
			for _, pic := range r.Pictures {
				add(pic)
			}
		}
	}
	for _, pic := range m.catalog {
		add(pic)
	}
}

// Reuse names and descriptions from earlier scans without fetching images.
func (m *review) loadCatalog() error {
	if m.library == nil {
		return nil
	}
	rows, err := m.library.Query("SELECT digest,name,description FROM meme_labels ORDER BY name COLLATE NOCASE,digest")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pic picture
		if err := rows.Scan(&pic.Group, &pic.Meme.Name, &pic.Meme.Description); err != nil {
			return err
		}
		if key := templateKey(pic.Meme.Name); key != "" {
			pic.Group = "name:" + key
		} else if m.p.preferences[pic.Group] == "" {
			continue
		}
		m.catalog = append(m.catalog, pic)
	}
	return rows.Err()
}

// Open the example that the user was inspecting, when it has a group.
func (m *review) focusMeme() {
	if len(m.list) == 0 {
		return
	}
	r := m.list[m.pos].items[m.item]
	if len(r.Pictures) == 0 {
		return
	}
	want := imageRef{m.pos, m.item, r.primary().image}
	for i, g := range m.memes {
		if g.pic.Group != r.Pictures[want.index].Group {
			continue
		}
		for j, ref := range g.members {
			if ref == want {
				m.groupPos, m.member = i, j
				return
			}
		}
	}
}

func (m *review) memeKey(key string) {
	row := m.memes[m.groupPos]
	switch key {
	case "up", "k":
		m.groupPos = max(0, m.groupPos-1)
		m.member = 0
	case "down", "j":
		m.groupPos = min(len(m.memes)-1, m.groupPos+1)
		m.member = 0
	case "esc":
		m.showMemes = false
		m.feedback = ""
	case "+":
		m.setPreference(&row.pic, "ignore")
	case "-":
		m.setPreference(&row.pic, "suggest")
	case "0":
		m.setPreference(&row.pic, "")
	case "left", "h", "right", "l", "enter", "i":
		n := len(row.members)
		if n == 0 {
			return
		}
		if key == "left" || key == "h" {
			m.member = (m.member + n - 1) % n
			return
		}
		if key == "right" || key == "l" {
			m.member = (m.member + 1) % n
			return
		}
		ref := row.members[m.member]
		m.pos, m.item, m.imageIndex = ref.account, ref.reply, ref.index
		m.scroll = 0
		if key == "i" {
			m.pictureView = true
			m.feedback = ""
			m.refreshPhoto()
		} else {
			m.showMemes = false
			m.detail = true
		}
	}
}

func (m review) memeRows(w, count int) []string {
	var rows []string
	start := max(0, min(m.groupPos-count/2, len(m.memes)-count))
	for i := start; i < start+count; i++ {
		g := m.memes[i]
		rating := muted.Render("  --   ")
		switch m.p.memeRule(g.pic).Action {
		case "ignore":
			rating = mint.Render(" GOOD  ")
		case "suggest":
			rating = " " + badRating + "   "
		default:
			var best *badMatch
			for _, ref := range g.members {
				pics := m.list[ref.account].items[ref.reply].Pictures
				best = strongestBad(pics[ref.index:ref.index+1], best)
			}
			if best != nil {
				rating = scoreStyle(float64(best.score)).Render(fmt.Sprintf(" %.2f  ", best.score))
			}
		}
		suffix := " saved"
		if len(g.members) > 0 {
			suffix = fmt.Sprintf(" ×%d", len(g.members))
		} else if len(g.pic.Data) > 0 {
			suffix = " hidden"
		}
		if score, ok := m.search.scores[g.pic.Group]; ok && w >= 46 {
			suffix = fmt.Sprintf(" %.2f", score) + suffix
		}
		title := clean(g.title)
		name := "  " + fit(title, w-10-ansi.StringWidth(suffix))
		if i == m.groupPos {
			name = focus.Render("❯ " + name[2:])
		}
		rows = append(rows, name+" "+rating+muted.Render(suffix))
	}
	return rows
}

func (m review) memePreview(row memeRow, w, h int) []string {
	pics := row.preview
	label := "Ignored in this thread"
	if len(row.members) > 0 {
		ref := row.members[m.member]
		c := m.list[ref.account]
		pics = c.items[ref.reply].Pictures[ref.index : ref.index+1]
		label = fmt.Sprintf("@%s  ·  %d/%d", clean(c.handle), m.member+1, len(row.members))
	} else if len(row.pic.Data) == 0 {
		lines := []string{muted.Render("Saved · not in this thread")}
		return append(lines, postExcerpt(row.pic.Meme.Description, w, h-1)...)
	}
	if b := pics[0].bad; b != nil {
		label += fmt.Sprintf("  ·  BAD %.2f · %s", b.score, b.title)
	}
	var lines []string
	if h >= 3 {
		lines = append(lines, mint.Bold(true).Render(label))
	}
	if caption := pics[0].Meme.Description; caption != "" && caption != row.title && h >= 6 {
		lines = append(lines, postExcerpt(caption, w, min(4, h/4))...)
	}
	return append(lines, m.pictureRows(pics, w, h-len(lines))...)
}

func (m review) memePanel(w int) []string {
	row := m.memes[m.groupPos]
	rows := m.rosterHeader()
	h := m.h - len(rows) - 2
	top := listPanelHeight(h, len(m.memes))
	title := fmt.Sprintf("Memes  %d/%d", m.groupPos+1, len(m.memes))
	if m.search.label != "" {
		title += " · " + m.search.label
	}
	if m.h < 18 && m.memeStatus != "" {
		title += "  ·  " + m.memeStatus
	}
	rows = append(rows, panel(title, w, top, m.memeRows(w-4, top-2))...)
	rows = append(rows, panel("Preview", w, h-top, m.memePreview(row, w-4, h-top-2))...)
	keys := "↑↓ move  tab report"
	if w >= 52 && len(row.members) > 0 {
		keys = "↑↓ move  ←→ image  i zoom  enter post  tab report"
	}
	var rate string
	if m.search.typing || m.search.busy {
		hint := "Enter search · Esc cancel"
		if m.visual != nil && m.visual.key != "" && len(m.visual.entries) > 0 && w >= 42 {
			hint = "Enter search via OpenRouter · Esc cancel"
		}
		if m.search.busy {
			hint = "Searching…"
		}
		return append(rows, mint.Render("/ "+m.search.text+"▏"), hint)
	}
	if m.visual == nil || len(m.visual.entries) == 0 {
		rate = "+ good  - bad  0 reset  / search"
	} else if w >= 52 {
		rate = "+ good   - bad   0 reset   / search   r similar"
	} else {
		rate = "+ good  - bad  0 reset  / r"
	}
	if m.search.label != "" {
		keys = "↑↓ move   esc reset   tab report"
		if len(row.members) > 0 && w >= 48 {
			keys += "   enter post"
		}
	}
	return append(rows, mint.Render(rate), keys)
}
