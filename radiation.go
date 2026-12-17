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
	tank    = lipgloss.NewStyle().Foreground(lipgloss.Color("#25754F"))
)

// Absolute count raises the baseline even in a huge thread. The fraction
// selected gives small reviews the same range as large ones.
func activity(n, total int) float64 {
	return .5*float64(n)/float64(max(total, 1)) + .5*float64(n)/float64(n+6)
}

// A scrolling train of irregular pulses. Each spike decays over three cells.
func geiger(width, beat int, level float64) string {
	var line strings.Builder
	for x := range width {
		t := beat + x
		peak := 0
		for age := range 3 {
			seed := (t - age + 7) * 7919
			chance := (math.Sin(float64(seed)*.731) + 1) / 2
			if chance < .005+.44*level*level {
				peak = max(peak, 2+int(5*level)-age*2)
			}
		}
		glyph := string([]rune("▁▂▃▄▅▆▇█")[peak])
		style := tank
		if peak > 0 {
			style = radium
		}
		if peak >= 5 {
			style = uranium
		}
		if peak == 7 {
			style = gold
		}
		line.WriteString(style.Render(glyph))
	}
	return line.String()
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
					row.WriteString(uranium.Render("◦"))
				} else {
					row.WriteString(radium.Render("▓"))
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

func (m review) instruments(w, n int) []string {
	level := activity(n, len(m.list))
	counter := fmt.Sprintf("☢ %03d CPM", int(math.Round(3+level*level*896)))
	position := fmt.Sprintf("Row %d/%d", m.pos+1, len(m.list))
	if m.savedAt != "" {
		position += "  Saved " + m.savedAt
	}
	space := w - ansi.StringWidth(counter) - ansi.StringWidth(position) - 4
	if space < 6 {
		return []string{uranium.Render(counter) + "  " + position}
	}
	height := 1
	if space >= 16 && w >= 52 && m.h >= 22 {
		height = 2
	}
	if space >= 16 && w >= 68 && m.h >= 28 {
		height = 3
	}
	vat := 0
	if height > 1 {
		vat = min(34, space/2)
	}
	wave := space
	if vat > 0 {
		wave -= vat + 4
	}
	rows := []string{uranium.Bold(true).Render(counter) + "  " + geiger(wave, m.beat, level) + "  " + muted.Render(position)}
	if vat == 0 {
		return rows
	}
	liquid := isotope(vat, height, m.beat, level)
	rows[0] += "  " + liquid[0]
	for y := 1; y < height; y++ {
		left := geiger(w-vat-4, m.beat+83, level)
		if y == 1 {
			full := (w - vat - 4) * n / max(1, len(m.list))
			left = radium.Render(strings.Repeat("━", full)) + tank.Render(strings.Repeat("─", w-vat-4-full))
		}
		rows = append(rows, left+"  "+liquid[y])
	}
	return rows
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
