package main

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

const (
	analyzePage = "Analyze thread"
	recent      = "Recent threads"
	history     = "Block history"
	library     = "Meme library"
	safety      = "Safe accounts"
	settings    = "Settings"
	loginPage   = "Sign in with Bluesky"
	helpPage    = "Keyboard"
)

type menuItem struct{ label, hint, value string }
type page struct {
	title string
	rows  []menuItem
	pos   int
	hint  string
}
type prompt struct {
	label, text string
	cursor      int
	submit      func(string) tea.Cmd
}
type desk struct {
	gallery                             gallery
	graphics                            graphics
	ctx                                 context.Context
	o                                   options
	p                                   policy
	w, h                                int
	started, timeNow, kick              time.Time
	start, quit                         bool
	link, notice, handle, did           string
	stack                               []page
	input                               *prompt
	question, busy                      string
	confirm                             func() tea.Cmd
	stop                                context.CancelFunc
	runs                                []blockReceipt
	memes                               []memeRow
	query                               string
	lockedLocal, lockedStill, lockedDry bool
	pendingLink                         string
}

func newDesk(ctx context.Context, o options, p policy) *desk {
	m := &desk{ctx: ctx, o: o, p: p, w: 80, h: 24, lockedDry: o.dryRun || o.cached || o.demo, lockedLocal: o.local, lockedStill: o.still}
	m.graphics.enabled = o.graphics == "kitty"
	m.graphics.probe = (o.graphics == "" || o.graphics == "auto") && probeGraphics()
	m.identity()
	m.home()
	return m
}

func (m *desk) identity() {
	m.handle = strings.TrimPrefix(m.o.handle(m.p), "@")
	m.did = ""
	if m.o.demo {
		m.handle = "offline.example"
		return
	}
	if m.o.mode() != modeLive {
		return
	}
	l, err := currentLogin()
	if err != nil {
		if !strings.Contains(err.Error(), "no saved session") {
			m.notice = err.Error()
		}
		return
	}
	if err = l.checkScopes(); err != nil {
		m.notice = err.Error()
		return
	}
	if m.handle != "" && !strings.EqualFold(m.handle, l.Handle) {
		m.notice = "Saved login @" + l.Handle + " differs from @" + m.handle
		return
	}
	m.handle = l.Handle
	m.did = string(l.Session.AccountDID)
}

func (m *desk) home() {
	m.stack = nil
	m.input = nil
	m.confirm = nil
	m.runs = nil
	m.memes = nil
	m.query = ""
	if m.pendingLink != "" && m.handle != "" && (m.o.mode() != modeLive || m.did != "") {
		m.ask("Bluesky post URL", m.pendingLink, m.scan)
	}
	var rows []menuItem
	if m.o.mode() == modeLive && m.did == "" {
		rows = append(rows, menuItem{loginPage, "Browser OAuth", ""})
	}
	hint := "Paste a post URL"
	if m.o.demo {
		hint = "Offline sample"
	} else if m.o.cached {
		hint = "Saved posts only"
	}
	rows = append(rows,
		menuItem{analyzePage, hint, ""},
		menuItem{recent, "Resume a review", ""},
		menuItem{history, "Inspect & undo", ""},
		menuItem{library, "Rate templates", ""},
		menuItem{safety, "Never block", ""},
		menuItem{settings, "Account & analysis", ""},
	)
	m.push("Main menu", rows, "↑↓ move   enter open   ? help   q quit")
}

func (m *desk) push(title string, rows []menuItem, hint string) {
	m.stack = append(m.stack, page{title: title, rows: rows, hint: hint})
}

func (m *desk) page() *page { return &m.stack[len(m.stack)-1] }

func (m *desk) ask(label, value string, submit func(string) tea.Cmd) {
	m.input = &prompt{label, value, len([]rune(value)), submit}
}

func (m *desk) verify(question string, f func() tea.Cmd) { m.question = question; m.confirm = f }

func (m *desk) scan(link string) tea.Cmd {
	if !m.o.demo && sourcePath(link) == "" {
		m.notice = "Use https://bsky.app/profile/…/post/…"
		return nil
	}
	m.input = nil
	m.pendingLink = ""
	m.start = true
	m.link = link
	return tea.Quit
}

func (m *desk) enterHandle(signIn bool) {
	label := "Your Bluesky handle"
	if signIn {
		label = loginPage
	}
	m.ask(label, m.handle, func(s string) tea.Cmd {
		s = strings.TrimPrefix(s, "@")
		if s == "" || strings.ContainsAny(s, " /@") {
			m.notice = "Enter a handle, e.g. alice.bsky.social"
			return nil
		}
		m.input = nil
		if !signIn {
			m.o.account = s
			m.did = ""
			m.handle = s
			m.home()
			return nil
		}
		return m.work("Approve access in your browser", func(ctx context.Context) (deskApply, error) {
			if err := signInWithBrowser(ctx, s); err != nil {
				return nil, err
			}
			return func() { m.o.account = s; m.identity(); m.home() }, nil
		})
	})
}

type deskApply func()
type deskResult struct {
	done deskApply
	err  error
}

func (m *desk) work(label string, job func(context.Context) (deskApply, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.busy = label
	m.stop = cancel
	return func() tea.Msg {
		defer cancel()
		done, err := job(ctx)
		return deskResult{done, err}
	}
}

func (m *desk) Init() tea.Cmd {
	if m.graphics.probe {
		return tea.Batch(graphicsQuery(), m.nextFrame())
	}
	return m.nextFrame()
}

func (m *desk) nextFrame() tea.Cmd {
	if m.o.still {
		return nil
	}
	if len(m.stack) > 1 && m.stop == nil {
		return tea.Tick(time.Second/5, func(t time.Time) tea.Msg { return frame(t) })
	}
	return tick()
}

func (m *desk) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.graphics.receive(msg)
	model, cmd := m.update(msg)
	if m.page().title == library {
		m.preparePreview()
		m.graphics.still = m.o.still
		return model, m.graphics.render(m.draw, cmd)
	}
	m.graphics.player.stop()
	return model, cmd
}

func (m *desk) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.ColorProfileMsg:
		m.gallery.mono = v.Profile <= colorprofile.ASCII
	case tea.WindowSizeMsg:
		m.w, m.h = v.Width, v.Height
	case frame:
		if len(m.stack) > 1 && m.stop == nil {
			return m, m.nextFrame()
		}
		m.timeNow = time.Time(v)
		return m, m.nextFrame()
	case deskResult:
		m.busy = ""
		m.stop = nil
		if v.done != nil {
			v.done()
		}
		if v.err != nil {
			m.notice = v.err.Error()
		}
		if m.quit {
			return m, tea.Quit
		}
	case tea.PasteMsg:
		if m.stop == nil && m.confirm == nil {
			if m.input == nil && len(m.stack) == 1 && sourcePath(strings.TrimSpace(v.Content)) != "" && !m.o.demo {
				if !m.ready() {
					m.pendingLink = strings.TrimSpace(v.Content)
					return m, nil
				}
				m.ask("Bluesky post URL", "", m.scan)
			}
			if m.input != nil {
				m.edit("", strings.TrimSpace(v.Content))
			}
		}
	case tea.KeyPressMsg:
		return m, m.key(v.String(), v.Text)
	}
	return m, nil
}

func (m *desk) ready() bool {
	if m.o.mode() == modeLive && m.did == "" {
		m.enterHandle(true)
		return false
	}
	if m.handle == "" {
		m.enterHandle(false)
		return false
	}
	return true
}

func (m *desk) edit(key, text string) tea.Cmd {
	in := m.input
	r := []rune(in.text)
	i := in.cursor
	switch key {
	case "esc":
		m.input = nil
		m.pendingLink = ""
		return nil
	case "enter":
		return in.submit(strings.TrimSpace(in.text))
	case "left":
		i = max(0, i-1)
	case "right":
		i = min(len(r), i+1)
	case "home", "ctrl+a":
		i = 0
	case "end", "ctrl+e":
		i = len(r)
	case "ctrl+u":
		r = nil
		i = 0
	case "backspace":
		if i > 0 {
			r = append(r[:i-1], r[i:]...)
			i--
		}
	case "delete":
		if i < len(r) {
			r = append(r[:i], r[i+1:]...)
		}
	default:
		if len(in.text)+len(text) <= 4096 {
			add := []rune(clean(text))
			r = append(r[:i], append(add, r[i:]...)...)
			i += len(add)
		}
	}
	in.text = string(r)
	in.cursor = i
	return nil
}

func (m *desk) key(key, text string) tea.Cmd {
	if key == "ctrl+c" {
		key = "esc"
	}
	if m.stop != nil {
		if key == "esc" || key == "q" {
			m.quit = m.quit || key == "q"
			m.stop()
			m.busy = "Stopping…"
		}
		return nil
	}

	m.notice = ""
	if m.w < 32 || m.h < 10 {
		if key == "q" {
			return tea.Quit
		}
		return nil
	}
	if text == "?" || text == "+" || text == "-" {
		key = text
	}
	if m.input != nil {
		return m.edit(key, text)
	}
	if key == "q" {
		return tea.Quit
	}
	if m.confirm != nil {
		f := m.confirm
		m.confirm = nil
		if key == "y" && len(m.questionLines()) <= m.h-6 {
			return f()
		}
		m.notice = "Cancelled"
		return nil
	}
	p := m.page()
	switch key {
	case "esc":
		if p.title == library {
			if m.gallery.zoom {
				m.gallery.zoom = false
				return nil
			}
			if m.query != "" {
				m.query = ""
				m.filterMemes()
				return nil
			}
			m.gallery = gallery{mono: m.gallery.mono}
			m.memes = nil
		}
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
		}
		return nil
	case "?":
		if p.title == helpPage {
			m.stack = m.stack[:len(m.stack)-1]
		} else {
			m.push(helpPage, []menuItem{{"↑ ↓   Enter", "Move and open", ""}, {"Esc", "Back one level", ""}, {"Paste URL", "Start from home", ""}, {"Space", "Select account", ""}, {"Enter in review", "Show details", ""}, {"Tab", "Memes / report", ""}, {"Ctrl+B", "Review selection", ""}, {"s", "Mark safe", ""}, {"o", "Open post", ""}, {"?", "View shortcuts", ""}}, "esc back")
		}
		return nil
	case "up", "k", "down", "j", "home", "end", "pgdown", "pgup":
		step := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "home": -len(p.rows), "end": len(p.rows), "pgdown": 8, "pgup": -8}[key]
		p.pos = max(0, min(len(p.rows)-1, p.pos+step))
		m.kick = time.Now()
		return nil
	}
	if p.title == library && key == "/" {
		m.ask("Search templates", m.query, func(q string) tea.Cmd { m.input = nil; m.query = q; m.filterMemes(); return nil })
		return nil
	}
	if p.title == safety && key == "a" && !m.o.demo && !m.o.cached {
		return m.addSafe()
	}
	if len(p.rows) == 0 {
		return nil
	}
	row := p.rows[p.pos]
	if p.title == library {
		if key == "i" || key == "enter" {
			m.gallery.zoom = !m.gallery.zoom
			return nil
		}
		return m.rate(key, row)
	}
	if p.title == history && key == "u" {
		return m.undo(m.runs[p.pos], -1)
	}
	if strings.HasPrefix(p.title, "Run #") && key == "u" {
		return m.undo(m.runs[m.stack[len(m.stack)-2].pos], p.pos)
	}
	if key != "enter" {
		return nil
	}
	switch p.title {
	case settings:
		return m.setting(row)
	case safety:
		return m.removeSafe(row)
	case recent:
		return m.scan(row.value)
	case history:
		m.inspect(m.runs[p.pos])
	case "Main menu":
		switch row.label {

		case loginPage:
			m.enterHandle(true)
		case settings:
			m.settings()
		default:
			if !m.ready() {
				return nil
			}
			if row.label == analyzePage {
				if m.o.demo {
					return m.scan("")
				}
				m.ask("Bluesky post URL", m.pendingLink, m.scan)
			} else {
				return m.load(row.label)
			}
		}
	}
	return nil
}
