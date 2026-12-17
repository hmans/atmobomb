package main

import (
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

// Group colors identify categories, independent of confidence or selection.
var groupColors = []string{"#FF977D", "#FFD485", "#C6A0FF", "#83CAFF", "#97E6AD", "#FFA4D3"}

func (o offense) badge() string {
	tag, color := "REVIEW", "#ADB2CA"
	switch {
	case strings.HasPrefix(o.id, "rule:"):
		color = groupColors[o.order%len(groupColors)]
		switch o.id {
		case "rule:death_wish":
			tag = "DEATH"
		case "rule:violence":
			tag = "THREAT"
		case "rule:ai_hostility":
			tag = "AI"
		default:
			tag = "RULE"
			words := strings.FieldsFunc(o.title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
			if len(words) > 0 {
				tag = ansi.Truncate(strings.ToUpper(words[0]), 6, "")
			}
		}
	case strings.HasPrefix(o.id, "image:name:"):
		tag, color = "MEME", "#97E6AD"
	case o.id == "images", strings.HasPrefix(o.id, "image:"):
		tag, color = "IMAGE", "#83CAFF"
	case o.id == "other":
		tag = "OTHER"
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(fit(tag, 6))
}
