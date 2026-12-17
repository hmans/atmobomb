package main

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	ink       = lipgloss.Color("#181527")
	mint      = lipgloss.NewStyle().Foreground(lipgloss.Color("#73FAD3"))
	gold      = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD485"))
	accent    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF875F"))
	replyText = lipgloss.NewStyle().Foreground(lipgloss.Color("#F3F4FC"))
	muted     = lipgloss.NewStyle().Foreground(lipgloss.Color("#999CAF"))
	focus     = lipgloss.NewStyle().Bold(true).Background(mint.GetForeground()).Foreground(ink)
	hazard    = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("#FF557D")).Foreground(ink)
)

// Keep post and configuration text separate from terminal control sequences.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

func (m review) width() int { return max(1, min(160, m.w-4)) }

func (m review) tooSmall() bool { return m.w < 32 || m.h < 10 }

func (m review) header(status string) string {
	badge := focus
	if m.mode == modeLive {
		badge = hazard
	}
	left := badge.Render(" " + m.mode + " ")
	w := m.width()
	room := max(ansi.StringWidth(left), w-ansi.StringWidth(status)-1)
	if room >= 24 {
		left += "  " + clean(m.owner)
	}
	if room >= 44 {
		left = accent.Render(titleWord) + "  " + left
	}
	return fit(left, room) + " " + gold.Render(status)
}

func (m review) screen(rows []string) tea.View {
	width := m.width()
	pad := strings.Repeat(" ", max(0, (m.w-width)/2))
	for i, line := range rows {
		rows[i] = pad + ansi.Truncate(line, width, "…")
	}
	v := tea.NewView(strings.Join(rows[:min(len(rows), max(1, m.h))], "\n"))
	v.AltScreen = true
	return v
}

func ruleLine(w int) string { return muted.Render(strings.Repeat("─", w)) }

var badRating = accent.Render("BAD")

func (b badMatch) badge() string {
	style := muted
	if b.score >= 85 {
		style = accent
	} else if b.score >= 70 {
		style = gold
	}
	return style.Render(fmt.Sprintf("BAD %d", b.score))
}

func (c candidate) indicator() string {
	if c.safe {
		return mint.Render("SAFE ")
	}
	if !c.scored {
		return muted.Render("  —  ")
	}
	level := min(5, max(0, int(c.peak*5+.5)))
	style := mint
	if level >= 4 {
		style = accent
	} else if level >= 2 {
		style = gold
	}
	return style.Render(strings.Repeat("█", level)) + muted.Render(strings.Repeat("·", 5-level))
}
