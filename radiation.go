package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	uranium = lipgloss.NewStyle().Foreground(lipgloss.Color("#B9FF48"))
	radium  = lipgloss.NewStyle().Foreground(lipgloss.Color("#45EE86"))
	liquid  = lipgloss.NewStyle().Foreground(lipgloss.Color("#3FBA72"))
	bubble  = uranium.Background(liquid.GetForeground())
	tank    = lipgloss.NewStyle().Foreground(lipgloss.Color("#25754F"))
)

// Absolute count raises the baseline even in a huge thread. The fraction
// selected gives small reviews the same range as large ones.
func activity(n, total int) float64 {
	return .5*float64(n)/float64(max(total, 1)) + .5*float64(n)/float64(n+6)
}

// A shallow tank with a turbulent surface and rising sparks.
func isotope(width, height, beat int, level float64) []string {
	rows := make([]string, height)
	t := float64(beat) * (.09 + .26*level)
	for y := range height {
		var row strings.Builder
		for x := range width {
			u := float64(x)
			wave := math.Sin(u*.57+t) + .6*math.Sin(u*1.13-t*1.7)
			depth := float64(y-height+1) + .22 + level*(float64(height)*.64+.31*wave)
			switch {
			case depth >= 1:
				if math.Sin(u*9+math.Floor(t+float64(y))*5) > .84 {
					row.WriteString(bubble.Render("◦"))
				} else {
					row.WriteString(liquid.Render("█"))
				}
			case depth > 0:
				row.WriteString(uranium.Render(string([]rune("▁▂▃▄▅▆▇█")[int(depth*8)])))
			default:
				phase := math.Mod(17*u+u*u*1.37+t*(1+.4*math.Cos(u)), float64(height)+2)
				if level > 0 && math.Abs(phase+depth) < .18+.48*level {
					row.WriteString(radium.Render(string([]rune("·∘✧")[x%3])))
				} else {
					row.WriteByte(' ')
				}
			}
		}
		rows[y] = tank.Render("│") + row.String() + tank.Render("│")
	}
	return rows
}

func (m review) bubbleBath(w, n int) []string {
	height := 2
	if m.h >= 28 {
		height = 3
	}
	return isotope(w-2, height, m.beat, activity(n, len(m.list)))
}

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
	title := fmt.Sprintf("%s · %d selected", mode, len(a.pending))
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
