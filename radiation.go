package main

import (
	"fmt"
	"math"
	"strings"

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

func (a *application) countdownView() tea.View {
	w := a.width()
	center := func(s string) string { return strings.Repeat(" ", max(0, (w-ansi.StringWidth(s))/2)) + s }
	title := fmt.Sprintf("SIMULATION · %d selected", len(a.pending))
	if a.mode == modeLive {
		title = fmt.Sprintf("LIVE · %d selected", len(a.pending))
	}
	rows := []string{a.header(fmt.Sprintf("T−0%d", a.remaining)), center(hazard.Render(" " + title + " "))}
	if a.h >= 14 {
		rows = append(rows, striped(w, a.beat))
	}
	digits := [4][5]int{{}, {4, 12, 4, 4, 14}, {30, 1, 14, 16, 31}, {30, 1, 14, 1, 30}}
	scale := 1
	if a.h >= 20 {
		scale = 2
	}
	if a.h >= 28 {
		scale = 3
	}
	top := max(0, (a.h-len(rows)-5*scale-3)/2)
	for range top {
		rows = append(rows, "")
	}
	for _, bits := range digits[a.remaining] {
		var line strings.Builder
		for x := range 5 {
			pixel := " "
			if bits&(16>>x) != 0 {
				pixel = "█"
			}
			line.WriteString(strings.Repeat(pixel, scale*2))
		}
		for range scale {
			rows = append(rows, center(accent.Render(line.String())))
		}
	}
	if a.h >= 14 {
		rows = append(rows, "", striped(w, a.beat))
	}
	return a.screen(a.footer(rows, center(gold.Render("esc abort   q quit"))))
}
