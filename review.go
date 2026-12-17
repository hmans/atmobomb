package main

import (
	"database/sql"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type review struct {
	manual                        map[string]bool // Accounts explicitly toggled with Space.
	discoveryStatus               string
	includeAll                    bool
	excludedAccounts              int
	plan                          *simulation
	refreshStatus                 string
	visual                        *visualIndex
	search                        memeSearch
	themeStatus                   string
	excluded                      int
	stats                         *threadReport
	reportPos                     int
	filter                        *reportFilter
	help                          bool
	helpOffset                    int
	native                        *graphics
	accountDID                    string
	groups                        map[string][]int
	frequencies                   map[string]int
	memes                         []memeRow
	catalog                       []picture
	hidden                        []candidate
	groupPos, member              int
	showMemes                     bool
	memeStatus                    string
	savedAt                       string
	mono                          bool
	thumbnails                    *thumbnailStrip
	meter                         *meter
	library                       *sql.DB
	imageIndex                    int
	pictureView, costs            bool
	list                          []candidate
	p                             policy
	mode, owner                   string
	root                          post
	pos, item, w, h, scroll, gaps int
	detail, approved              bool
	selected                      map[int]bool
	pending                       []int
	beat                          int
	feedback                      string
	until                         time.Time
}

func (m review) Init() tea.Cmd { return nil }

func (m *review) toggle(i int) {
	if m.list[i].safe {
		m.flash("Safe accounts cannot be selected")
		return
	}
	if m.manual == nil {
		m.manual = map[string]bool{}
	}
	m.manual[m.list[i].did] = true
	m.flipSelection(i)
}

func (m *review) flipSelection(i int) {
	if m.selected[i] {
		delete(m.selected, i)
		return
	}
	if m.selected == nil {
		m.selected = make(map[int]bool)
	}
	m.selected[i] = true
}

// Freeze the selected accounts until the user confirms or cancels.
func (m *review) confirmSelection() {
	if len(m.selected) == 0 {
		m.flash("Select an account with Space first")
		return
	}
	m.pending = make([]int, 0, len(m.selected))
	for i := range m.list {
		if m.selected[i] && !m.list[i].safe {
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

func (m review) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case visualResult:
		m.search.busy = false
		m.rankImages(k.text, k.vector, "")
	case browserResult:
		if k.err != nil {
			m.flash("Could not open browser")
		}
	case tea.WindowSizeMsg:
		m.helpOffset = 0
		m.w = k.Width
		m.h = k.Height
		m.scroll = 0
		if m.tooSmall() {
			m.pending = nil
		}
	case tea.KeyPressMsg:
		key := k.String()
		if key != "ctrl+c" && (m.search.typing || m.search.busy) {
			cmd := m.searchKey(k)
			return m, cmd
		}
		if key == "ctrl+c" || key == "q" {
			return m, tea.Quit
		}
		if m.tooSmall() {
			if key == "esc" {
				m.pending = nil
			}
			return m, nil
		}
		if len(m.pending) > 0 {
			switch key {
			case "esc":
				m.pending = nil
			case "enter":
				if m.plan != nil && (m.plan.checking || m.plan.ready == 0 || m.plan.failure != "") {
					return m, nil
				}
				m.approved = true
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
		if m.costs {
			if key == "esc" || key == "$" || key == "enter" {
				m.costs = false
			}
			return m, nil
		}
		if m.stats != nil {
			if k.Text == "+" || k.Text == "-" {
				key = k.Text
			}
			m.reportKey(key)
			return m, nil
		}
		if m.filter != nil && !m.pictureView && (key == "tab" || key == "esc" && !m.detail) {
			m.returnToReport()
			return m, nil
		}
		if key == "ctrl+b" {
			if m.mode == modeLive && m.savedAt != "" {
				m.flash("Live blocks require a successful refresh")
				return m, nil
			}
			m.confirmSelection()
			return m, nil
		}
		if key == "tab" && !m.pictureView {
			if m.showMemes || len(m.memes) == 0 {
				m.resetSearch()
				m.openReport()
				return m, nil
			}
			m.showMemes = true
			m.detail = false
			m.feedback = ""
			m.focusMeme()
			return m, nil
		}
		if key == "a" && m.filter == nil && !m.showMemes && !m.pictureView {
			m.toggleAllAccounts()
			return m, nil
		}
		if len(m.list) == 0 && !m.showMemes {
			if key == "esc" {
				return m, tea.Quit
			}
			return m, nil
		}
		if key == "o" {
			return m, m.openPost()
		}
		if m.pictureView {
			m.photoKey(key)
			return m, nil
		}
		if m.showMemes {
			if k.Text == "+" || k.Text == "-" {
				key = k.Text
			}
			switch key {
			case "/":
				m.search.typing = true
				m.search.text = ""
			case "r":
				m.relatedImages()
			case "esc":
				if m.search.label != "" {
					m.resetSearch()
				} else {
					m.memeKey(key)
				}
			default:
				if key == "+" || key == "-" || key == "0" {
					m.resetSearch()
				}
				m.memeKey(key)
				if !m.showMemes {
					m.resetSearch()
				}
			}
			return m, nil
		}
		c := &m.list[m.pos]
		switch key {
		case "s":
			m.markSafe()
		case "$":
			m.costs = m.meter != nil
		case "i":
			m.enlarge()
		case "up", "k", "down", "j":
			next := m.pos + 1
			if key == "up" || key == "k" {
				next = m.pos - 1
			}
			if next >= 0 && next < len(m.list) {
				m.pos, m.item, m.scroll = next, 0, 0
				if m.filter != nil {
					m.item = m.filter.row.hits[next].item
				}
			}
		case "pgup", "pgdown":
			m.scrollDetails(key == "pgdown")
		case "left", "h":
			m.item = max(0, m.item-1)
			m.scroll = 0
		case "right", "l":
			m.item = min(len(c.items)-1, m.item+1)
			m.scroll = 0
		case "space", " ":
			m.toggle(m.pos)
		case "enter", "esc":
			if key == "esc" && !m.detail {
				return m, tea.Quit
			}
			m.detail = key == "enter" && !m.detail
			m.scroll = 0
		}
	}
	return m, nil
}

func (p post) link() string {
	return "https://bsky.app/profile/" + url.PathEscape(p.Author.DID) + "/post/" + url.PathEscape(p.URI[strings.LastIndex(p.URI, "/")+1:])
}

// Keep manual picks visible in both views. Remap by DID because merging
// lower scores into the ranked list changes the indices used by Ctrl+B.
func (m *review) toggleAllAccounts() {
	if !m.includeAll && len(m.hidden) == 0 {
		return
	}
	m.includeAll = !m.includeAll
	var current string
	if len(m.list) > 0 {
		current = m.list[m.pos].did
	}
	picked := map[string]bool{}
	for i, on := range m.selected {
		if on {
			picked[m.list[i].did] = true
		}
	}
	accounts := append(m.list, m.hidden...)
	m.list = nil
	m.hidden = nil
	for _, c := range accounts {
		if m.includeAll || c.label != "" || picked[c.did] || c.safe {
			m.list = append(m.list, c)
		} else {
			m.hidden = append(m.hidden, c)
		}
	}
	rankAccounts(m.list)
	m.selected = map[int]bool{}
	m.pos = 0
	for i, c := range m.list {
		if picked[c.did] && !c.safe {
			m.selected[i] = true
		}
		if c.did == current {
			m.pos = i
		}
	}
	if len(m.list) == 0 || m.list[m.pos].did != current {
		m.detail = false
		m.item = 0
		m.scroll = 0
	}
	m.groupPos, m.member = 0, 0
	m.indexMemes(m.memeStatus)
	m.feedback = ""
}
