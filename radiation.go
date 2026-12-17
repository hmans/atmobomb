package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	uranium = lipgloss.NewStyle().Foreground(lipgloss.Color("#B9FF48"))
	radium  = lipgloss.NewStyle().Foreground(lipgloss.Color("#45EE86"))
	tank    = lipgloss.NewStyle().Foreground(lipgloss.Color("#25754F"))
)

// Mirror the moving stripes so their ends stay equally far from the digit.
func countdownStripe(width, beat int) string {
	var left, right strings.Builder
	for x := range width / 2 {
		slash := (x+beat/2)%4 < 2
		if slash {
			left.WriteRune('╱')
		} else {
			left.WriteByte(' ')
		}
		if (width/2-1-x+beat/2)%4 < 2 {
			right.WriteRune('╲')
		} else {
			right.WriteByte(' ')
		}
	}
	return left.String() + right.String()
}

func (a *application) countdownView(elapsed time.Duration) tea.View {
	w := a.width()
	rows := make([]string, a.h)
	center := func(text string) string {
		text = ansi.Truncate(text, w, "…")
		return strings.Repeat(" ", (w-ansi.StringWidth(text))/2) + accent.Render(text)
	}
	mode := "SIMULATION"
	if a.mode == modeLive {
		mode = "LIVE"
	}
	n := len(a.pending)
	if a.plan != nil {
		n = a.plan.ready
	}
	title := fmt.Sprintf("%s · %d selected", mode, n)
	if a.mode == modeLive && a.owner != "" && ansi.StringWidth(title+a.owner)+3 <= w {
		title = clean(a.owner) + " · " + title
	}
	rows[0] = center(title)
	rows[a.h-1] = center("esc abort   q quit")

	digits := [4][5]int{{}, {4, 12, 4, 4, 14}, {30, 1, 14, 16, 31}, {30, 1, 14, 1, 30}}
	scale := min(3, max(1, (a.h-8)/5), w/10)
	top := (a.h - 5*scale) / 2
	if top >= 3 {
		stripe := center(countdownStripe(min(w, 10*scale+24), a.beat))
		rows[top-2] = stripe
		rows[top+5*scale+1] = stripe
	}
	for y, bits := range digits[a.remaining] {
		var line strings.Builder
		for x := range 5 {
			pixel := " "
			if bits&(16>>x) != 0 {
				pixel = "█"
			}
			line.WriteString(strings.Repeat(pixel, scale*2))
		}
		rendered := center(line.String())
		for j := range scale {
			rows[top+y*scale+j] = rendered
		}
	}
	return a.particleScreen(rows, elapsed.Seconds())
}
