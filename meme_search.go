package main

import (
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type memeSearch struct {
	typing, busy bool
	text, label  string
	scores       map[string]float32
}
type visualResult struct {
	text   string
	vector []float32
}

func (m *review) searchKey(k tea.KeyPressMsg) tea.Cmd {
	if m.search.busy {
		return nil
	}
	switch k.String() {
	case "esc":
		m.search.typing = false
	case "enter":
		text := strings.Join(strings.Fields(m.search.text), " ")
		m.search.typing = false
		if text == "" {
			return nil
		}
		v := m.visual
		if v == nil || len(v.entries) == 0 {
			m.rankImages(text, nil, "")
			return nil
		}
		m.search.busy = true
		return func() tea.Msg { return visualResult{text, v.query(text)} }
	case "backspace":
		_, n := utf8.DecodeLastRuneInString(m.search.text)
		m.search.text = m.search.text[:len(m.search.text)-n]
	default:
		if len(m.search.text)+len(k.Text) <= 512 {
			m.search.text += clean(k.Text)
		}
	}
	return nil
}

func (m *review) resetSearch() {
	if m.search.label == "" {
		return
	}
	group := m.memes[m.groupPos].pic.Group
	m.indexMemes(m.memeStatus)
	for i, row := range m.memes {
		if row.pic.Group == group {
			m.groupPos = i
			break
		}
	}
	m.member = 0
	m.search = memeSearch{}
}

func (m *review) relatedImages() {
	row := m.memes[m.groupPos]
	if m.visual != nil {
		if len(row.members) > 0 {
			ref := row.members[m.member]
			vector := m.list[ref.account].items[ref.reply].Pictures[ref.index].vector
			if len(vector) > 0 {
				m.rankImages(row.title, vector, row.pic.Group)
				return
			}
		}
		vectors := m.visual.byGroup()[row.pic.Group]
		if len(vectors) > 0 {
			m.rankImages(row.title, vectors[0], row.pic.Group)
			return
		}
	}
	m.flash("No image vector available")
}

// Rank only meme rows. Account indices and selection stay unchanged.
func (m *review) rankImages(text string, vector []float32, source string) {
	scores := map[string]float32{}
	m.resetSearch()
	label := "Search · " + text
	if vector != nil {
		for _, e := range m.visual.entries {
			if e.group == source {
				continue
			}
			score := cosine(vector, e.vector)
			if old, ok := scores[e.group]; !ok || score > old {
				scores[e.group] = score
			}
		}
		if source != "" {
			label = "Similar · " + text
		}
	} else {
		label = "Local text · " + text
		for _, row := range m.memes {
			if strings.Contains(strings.ToLower(row.title+" "+row.pic.Meme.Description), strings.ToLower(text)) {
				scores[row.pic.Group] = 1
			}
		}
	}
	if len(scores) == 0 {
		m.flash("No matching images")
		return
	}
	rows := make([]memeRow, 0, len(scores))
	for _, row := range m.memes {
		if _, ok := scores[row.pic.Group]; ok {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		m.flash("No matching images")
		return
	}
	sort.SliceStable(rows, func(i, j int) bool { return scores[rows[i].pic.Group] > scores[rows[j].pic.Group] })
	if vector != nil {
		rows = rows[:min(12, len(rows))]
	} else {
		scores = nil
	}
	m.memes = rows
	m.groupPos, m.member = 0, 0
	m.search = memeSearch{label: clean(label), scores: scores}
	m.feedback = ""
}
