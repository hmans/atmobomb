package main

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var sparkColors = []lipgloss.Style{muted, gold, mint, radium, uranium, accent, phosphor[6], tank}

// Each key ignites its own shower. Keep the trajectories tied to the
// review clock so redraws and key repeats cannot speed them up.
func (m review) codeDisplay(w int) []string {
	pad := m.lockPadding()
	h := 5 + 2*pad
	pixels := make([]blastPixel, w*h)
	put := func(x, y int, c rune, color int) {
		if x >= 0 && x < w && y >= 0 && y < h {
			pixels[y*w+x] = blastPixel{c, color}
		}
	}
	left := (w - 54) / 2
	armed := m.typed == confirmWord
	for i := range len(confirmWord) {
		active := i < len(m.typed)
		age := m.beat - m.ignition[i]
		count := 4
		if active {
			count = 14
		}
		if armed {
			count = 32
		}
		for j := range count {
			seed := float64(41*i + j)
			angle := seed * 2.39996
			dy, dx := math.Sincos(angle)
			speed := .65 + .35*math.Sin(seed*17)
			// The first wave starts together. Later sparks respawn out of phase.
			t := math.Mod(float64(m.beat)+seed*7.31, 18)
			if active && age < 14 && j%2 == 0 {
				t = float64(age)
			}
			radius := 2 + t*speed
			x := float64(left+11*i) + 4.5 + dx*radius*1.65
			y := float64(pad+2) + dy*radius*.54 + .013*t*t
			color := 7
			glyph := '·'
			if active {
				color = 3 + j%3
				if t < 7 {
					glyph = []rune("✧✦∘+")[j%4]
				}
				if armed && j%3 == 0 {
					put(int(math.Round(x-dx*2)), int(math.Round(y-dy)), '·', 3)
					glyph = []rune("✶✦◆")[(j/3)%3]
					color = 6
				}
			}
			put(int(math.Round(x)), int(math.Round(y)), glyph, color)
		}
	}
	// Electric arcs run from the edges into the armed lettering.
	if armed {
		for _, dir := range []int{-1, 1} {
			y := h / 2
			for j := range left {
				x := j
				if dir > 0 {
					x = w - 1 - j
				}
				step := int(math.Round(math.Sin(float64(j*13+m.beat/2*7+dir) * 1.71)))
				next := max(0, min(h-1, y+step))
				glyph := '─'
				if (next-y)*dir > 0 {
					glyph = '╱'
				} else if next != y {
					glyph = '╲'
				}
				color := 2
				if (j+m.beat)%6 < 2 {
					color = 6
				}
				put(x, y, glyph, color)
				y = next
			}
		}
	}
	// Draw solid letters last. Only their highlights move.
	for i, c := range confirmWord {
		for y, bits := range glyphs[c] {
			for x := range 10 {
				if bits&(16>>(x/2)) == 0 {
					continue
				}
				glyph, color := '░', 0
				if i == len(m.typed) {
					color = 1
				}
				if i < len(m.typed) {
					glyph, color = '█', 2
					if m.beat-m.ignition[i] < 3 {
						color = 4
					}
					if armed {
						band := (x + 11*i + 2*y + 80 - m.beat*2%80) % 80
						if band < 9 {
							color = 4
						}
						if band < 3 {
							color = 6
						}
					}
				}
				put(left+11*i+x, pad+y, glyph, color)
			}
		}
	}
	return renderPixels(pixels, w, sparkColors)
}

func (m review) fuses(button string, w int) string {
	gap := max(0, (w-ansi.StringWidth(button))/2)
	if m.typed != confirmWord || gap < 3 {
		return strings.Repeat(" ", gap) + button
	}
	var left, right strings.Builder
	for i := range gap - 1 {
		left.WriteRune([]rune("·  ›»▶")[((gap-i)+m.beat)%6])
		right.WriteRune([]rune("·  ‹«◀")[(i+1+m.beat)%6])
	}
	return uranium.Render(left.String()) + " " + button + " " + uranium.Render(right.String())
}
