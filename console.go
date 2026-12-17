package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *review) flash(s string) { m.feedback = s; m.until = time.Now().Add(1800 * time.Millisecond) }

func (m review) chatter() string {
	if time.Now().Before(m.until) {
		return m.feedback
	}
	if m.selected[m.pos] {
		return "I have put a tiny traffic cone on this one."
	}
	lines := []string{
		"I have read the replies and would like a new job.",
		"Do NOT feed the replies after midnight.",
		"Somewhere, perfectly good grass is going untouched.",
		"The vibes have violated the Geneva Conventions.",
		"My therapist says this counts as exposure therapy.",
		"I can hear the discourse through the concrete.",
	}
	return lines[m.pos%len(lines)]
}

func (m review) detailHeight() int { return max(1, m.h-5) }

func (m review) lines() []string {
	c := m.list[m.pos]
	r := c.items[m.item]
	p := r.Post
	reason := r.reason
	if reason == "" {
		reason = "No rule matched"
	}
	var lines []string
	w := m.width()
	section := func(label, body string) {
		lines = append(lines, gold.Bold(true).Render(label))
		if body == "" {
			body = "(no text)"
		}
		for _, line := range strings.Split(body, "\n") {
			lines = append(lines, strings.Split(ansi.Hardwrap(clean(line), w, false), "\n")...)
		}
		lines = append(lines, "")
	}
	section(fmt.Sprintf("☢  REPLY %d/%d   @%s", m.item+1, len(c.items), clean(c.handle)), p.Record.Text)
	section("Match", reason)
	if m.mode != modeDemo {
		section("Open on Bluesky", p.link())
	}
	if r.Parent != "" && r.Parent != m.root {
		section("In reply to", r.Parent)
	}
	section("Original post", m.root)
	return lines
}

func (m review) heading() string {
	label := fmt.Sprintf("%d/%d selected", len(m.selected), len(m.list))
	if m.gaps > 0 {
		label += fmt.Sprintf(" · %d gaps", m.gaps)
	}
	return m.header(label)
}

func (m review) details(w int) []string {
	state := "○ not selected"
	if m.selected[m.pos] {
		state = "✹ selected"
	}
	rows := []string{m.heading(), accent.Render("Reply autopsy") + "   " + state, ruleLine(w)}
	lines := m.lines()
	rows = append(rows, lines[m.scroll:min(len(lines), m.scroll+m.detailHeight())]...)
	help := "↑↓ scroll   ←→ replies   space toggle   esc back"
	if w < 48 {
		help = "↑↓ scroll  ←→ reply  esc back"
	}
	return m.footer(rows, muted.Render(help))
}

// Keep navigation in the same place as the reply length changes.
func (m review) footer(rows []string, help ...string) []string {
	for len(rows) < m.h-len(help)-1 {
		rows = append(rows, "")
	}
	return append(append(rows, ruleLine(m.width())), help...)
}

func (m review) roster(w, n int) []string {
	rows := []string{m.heading()}
	tall := m.h >= 18
	preview := min(7, max(2, m.h-12))
	if tall {
		meter := min(20, w/3)
		filled := meter * n / len(m.list)
		if n > 0 {
			filled = max(1, filled)
		}
		bar := accent.Render(strings.Repeat("▰", filled)) + muted.Render(strings.Repeat("▱", meter-filled))
		rows = append(rows, fmt.Sprintf("Silo %s   Row %d/%d", bar, m.pos+1, len(m.list)))
	}
	col := min(35, (w-7)/2)
	if w >= 48 {
		rows = append(rows, muted.Render("     "+fit("Account", col)+"  Match"))
	}
	// Two help rows, footer divider, preview divider and optional mascot caption.
	size := m.h - len(rows) - preview - 4
	if tall {
		size--
	}
	size = max(1, min(len(m.list), size))
	start := max(0, min(m.pos-size/2, len(m.list)-size))
	for i := start; i < start+size; i++ {
		rows = append(rows, m.accountRow(i, col, w))
	}
	rows = append(rows, ruleLine(w))
	rows = append(rows, m.preview(w, preview)...)
	if tall {
		rows = append(rows, muted.Render("☣  "+m.chatter()))
	}
	if w < 54 {
		return m.footer(rows, "↑↓ move  ←→ reply  ↵ details", "space mark  b review  q quit")
	}
	return m.footer(rows, mint.Render("↑↓ move   ←→ replies   space toggle   enter details"), "a select matches   n clear   b review blocks   q quit")
}

func (m review) accountRow(i, col, w int) string {
	row := m.list[i]
	cursor, mark := " ", "○"
	if m.selected[i] {
		mark = "✹"
	}
	if i == m.pos {
		cursor = "❯"
	}
	name := fit("@"+clean(row.handle), col)
	line := fit(cursor+" "+mark+"  "+name+"  "+clean(row.reason), w)
	if i == m.pos {
		return focus.Render(line)
	}
	if m.selected[i] {
		return accent.Render(line)
	}
	return line
}

func (m review) preview(w, preview int) []string {
	c := m.list[m.pos]
	r := c.items[m.item]
	label := fmt.Sprintf("Reply %d/%d", m.item+1, len(c.items))
	if m.mode != modeDemo {
		label = ansi.SetHyperlink(r.Post.link()) + label + " ↗" + ansi.ResetHyperlink()
	}
	reason := r.reason
	if reason == "" {
		reason = "No rule matched"
	}
	text := clean(r.Post.Record.Text)
	if strings.TrimSpace(text) == "" {
		text = "No text. Open the post to inspect the media."
	}
	art := gremlin(m.beat, m.selected[m.pos], false)
	col := w
	if w >= 60 && preview == 7 {
		col -= 19
	}
	pane := []string{gold.Bold(true).Render(label) + "  " + clean(reason)}
	body := strings.Split(ansi.Hardwrap(text, col, false), "\n")
	for i := 0; i < preview-1; i++ {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		if preview >= 5 && i == preview-2 {
			line = muted.Render("↳ " + clean(r.Parent))
		} else if i == preview-3 && len(body) > i+1 && preview >= 5 {
			line = ansi.Truncate(line, col-1, "") + "…"
		}
		pane = append(pane, line)
	}
	if col < w {
		for i, line := range pane {
			pane[i] = fit(line, col) + art[i]
		}
	}
	return pane
}

func (m review) View() tea.View {
	w := m.width()
	n := len(m.selected)
	var rows []string
	switch {
	case m.tooSmall():
		rows = []string{m.mode + " · " + fmt.Sprint(n) + " selected", "Resize to 32×10", "q quit"}
	case len(m.pending) > 0:
		rows = m.manifest(w, n)
	case m.detail:
		rows = m.details(w)
	default:
		rows = m.roster(w, n)
	}
	return m.screen(rows)
}
