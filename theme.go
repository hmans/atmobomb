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

var hiddenStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF557D"))
var hiddenTag = hiddenStyle.Render("HIDDEN")

var badRating = accent.Render("BAD")

func scoreStyle(score float64) lipgloss.Style {
	if score >= .7 {
		return accent
	}
	if score >= .3 {
		return gold
	}
	return mint
}

func (c candidate) indicator() string {
	if c.safe {
		return mint.Render("SAFE      ")
	}
	if !c.scored {
		return muted.Render("  —       ")
	}
	score := min(1, max(0, c.peak))
	ticks := int(40*score + .5)
	if ticks == 0 && score >= .005 {
		ticks = 1
	}
	bar := strings.Repeat("█", ticks/8)
	if ticks%8 != 0 {
		bar += string([]rune(" ▏▎▍▌▋▊▉")[ticks%8])
	}
	style := scoreStyle(score)
	return style.Render(bar) + muted.Render(strings.Repeat("·", 5-(ticks+7)/8)) + style.Render(fmt.Sprintf(" %.2f", score))
}
