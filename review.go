package main

import (
	"database/sql"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type review struct {
	menu                          bool
	menuPos                       int
	help                          bool
	helpOffset                    int
	native                        *graphics
	accountDID                    string
	groups                        map[string][]int
	frequencies                   map[string]int
	memes                         []memeRow
	groupPos, member              int
	showMemes                     bool
	memeStatus                    string
	savedAt                       string
	mono                          bool
	photoRows                     []string
	thumbnails                    *thumbnailStrip
	meter                         *meter
	library                       *sql.DB
	imageIndex                    int
	pictureView, costs            bool
	list                          []candidate
	p                             policy
	mode, root, owner             string
	pos, item, w, h, scroll, gaps int
	detail, approved              bool
	selected                      map[int]bool
	pending                       []int
	typed                         string
	ignition                      [len(confirmWord)]int
	beat, page                    int
	feedback                      string
	until                         time.Time
}

func (m review) Init() tea.Cmd { return nil }

func (m *review) toggle(i int) {
	if m.selected[i] {
		delete(m.selected, i)
		return
	}
	if m.selected == nil {
		m.selected = make(map[int]bool)
	}
	m.selected[i] = true
}

// The confirmation list and the eventual write use the same ordered selection.
func (m *review) openManifest() {
	if len(m.selected) == 0 {
		m.flash("Select an account with Space first")
		return
	}
	m.typed = ""
	m.page = 0
	m.pending = make([]int, 0, len(m.selected))
	for i := range m.list {
		if m.selected[i] {
			m.pending = append(m.pending, i)
		}
	}
}

func (m review) ids() []string {
	ids := make([]string, len(m.pending))
	for i, index := range m.pending {
		ids[i] = m.list[index].did
	}
	return ids
}

func (m *review) confirmKey(k tea.KeyPressMsg) {
	switch k.String() {
	case "down", "j":
		m.page = min(max(0, len(m.pending)-m.manifestSize()), m.page+1)
	case "up", "k":
		m.page = max(0, m.page-1)
	case "esc":
		m.pending = nil
		m.typed = ""
	case "backspace":
		if m.typed != "" {
			m.typed = m.typed[:len(m.typed)-1]
		}
	case "enter":
		m.approved = m.typed == confirmWord
	default:
		if k.Text != "" && strings.HasPrefix(confirmWord, m.typed+k.Text) {
			for i := len(m.typed); i < len(m.typed)+len(k.Text); i++ {
				m.ignition[i] = m.beat
			}
			m.typed += k.Text
		}
	}
}

const confirmWord = "BLOCK"

func (m review) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.helpOffset = 0
		m.w = k.Width
		m.h = k.Height
		if m.pictureView {
			m.refreshPhoto()
		}
		m.scroll = 0
		m.page = 0
		if m.tooSmall() {
			m.typed = ""
		}
	case tea.KeyPressMsg:
		key := k.String()
		if key == "ctrl+c" || key == "q" {
			return m, tea.Quit
		}
		if m.tooSmall() {
			if key == "esc" {
				m.pending = nil
				m.typed = ""
			}
			return m, nil
		}
		if key == "?" || k.Text == "?" {
			m.help = !m.help
			m.helpOffset = 0
			return m, nil
		}
		if m.help {
			switch key {
			case "esc", "enter":
				m.help = false
			case "down", "j":
				m.helpOffset = min(m.helpOffset+1, max(0, len(m.helpLines())-(m.h-3)))
			case "up", "k":
				m.helpOffset = max(0, m.helpOffset-1)
			}
			return m, nil
		}
		if len(m.pending) > 0 {
			m.confirmKey(k)
			if m.approved {
				return m, tea.Quit
			}
			return m, nil
		}
		if m.costs {
			if key == "esc" || key == "$" || key == "enter" {
				m.costs = false
			}
			return m, nil
		}
		if m.menu {
			m.menuKey(key)
			return m, nil
		}
		if key == "m" {
			m.menu = true
			m.menuPos = 0
			return m, nil
		}
		if m.pictureView {
			m.photoKey(key)
			return m, nil
		}
		if m.showMemes {
			m.memeKey(key)
			return m, nil
		}
		c := &m.list[m.pos]
		switch key {
		case "tab":
			if len(m.memes) > 0 {
				m.detail = false
				m.showMemes = true
			}
		case "$":
			m.costs = m.meter != nil
		case "i":
			m.enlarge()
		case "up", "k":
			if m.detail {
				m.scroll = max(0, m.scroll-1)
			} else {
				m.pos = max(0, m.pos-1)
				m.item = 0
			}
		case "down", "j":
			if m.detail {
				m.scroll = min(m.scroll+1, max(0, len(m.lines())-m.detailHeight()))
			} else {
				m.pos = min(len(m.list)-1, m.pos+1)
				m.item = 0
			}
		case "left", "h":
			m.item = max(0, m.item-1)
			m.scroll = 0
		case "right", "l":
			m.item = min(len(c.items)-1, m.item+1)
			m.scroll = 0
		case "space", " ":
			m.toggle(m.pos)
		case "a":
			m.selectSuggestions()
			m.flash("Selection replaced with automatic picks")
		case "n":
			m.selected = nil
		case "enter", "esc":
			m.detail = key == "enter" && !m.detail
			m.scroll = 0
		case "b":
			m.openManifest()
		}
	}
	return m, nil
}

func (p post) link() string {
	return "https://bsky.app/profile/" + url.PathEscape(p.Author.DID) + "/post/" + url.PathEscape(p.URI[strings.LastIndex(p.URI, "/")+1:])
}
