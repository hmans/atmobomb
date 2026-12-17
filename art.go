package main

import (
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The little fuse gremlin gets increasingly nervous at the keyboard.
func gremlin(beat int, selected, armed bool) []string {
	eyes, mouth := "◉   ◉", " ▿ "
	if selected {
		eyes = "♥   ♥"
		mouth = " ω "
	}
	if armed {
		eyes = "◎   ◎"
		mouth = " Д "
	}
	if beat%29 == 13 {
		eyes = "━   ━"
	}
	spark := []string{"╲✹╱", "─✷─", "╱✦╲", " ✺ "}[beat%4]
	color := mint
	if armed {
		color = accent
	} else if selected {
		color = gold
	}
	return []string{
		"          " + color.Render("╭─") + gold.Render(spark),
		color.Render("       ▄██▀"),
		color.Render("    ▄████████▄"),
		color.Render("   █▛ ") + eyes + color.Render("  █"),
		color.Render("   ██  ") + accent.Render(mouth) + color.Render("  ██"),
		color.Render("    ▀████████▀"),
		color.Render("     ▟▛    ▜▙"),
	}
}

func striped(w, beat int) string {
	pattern := []string{"╱╱  ", " ╱╱ ", "  ╱╱", "╱  ╱"}[(beat/2)%4]
	return accent.Render(ansi.Truncate(strings.Repeat(pattern, w/4+1), w, ""))
}

func codeDisplay(typed int) []string {
	rows := make([]string, 5)
	for i, c := range confirmWord {
		for y, bits := range glyphs[c] {
			var line string
			for x := range 5 {
				if bits&(16>>x) == 0 {
					line += "  "
				} else if i < typed {
					line += "██"
				} else {
					line += "░░"
				}
			}
			style := muted
			if i < typed {
				style = mint
			} else if i == typed {
				style = gold
			}
			rows[y] += style.Render(line) + " "
		}
	}
	return rows
}

// Five-bit scanlines for the eight-letter marquee.
var glyphs = map[rune][5]int{
	'L': {16, 16, 16, 16, 31}, 'C': {15, 16, 16, 16, 15},
	'A': {14, 17, 31, 17, 17}, 'T': {31, 4, 4, 4, 4},
	'O': {14, 17, 17, 17, 14}, 'M': {17, 27, 21, 17, 17},
	'B': {30, 17, 30, 17, 30}, 'K': {17, 18, 28, 18, 17},
	'!': {4, 4, 4, 0, 4},
}

func marquee(width int, seconds, age float64, ready bool) []string {
	if ready {
		age -= windup
		ready = age >= 0
	}
	word := "ATOMBOMB"
	if ready && age > .43 {
		word = "KABOOM!!"
	}
	canvas := make([][]rune, 7)
	for i := range canvas {
		canvas[i] = []rune(strings.Repeat(" ", width))
	}
	for i, ch := range word {
		dy := int(math.Round(math.Sin(seconds*5+float64(i)*.83) * .6))
		for y, bits := range glyphs[ch] {
			for x := range 5 {
				if bits&(16>>x) == 0 {
					continue
				}
				px, py := (width-47)/2+6*i+x, 1+y+dy
				brick := '█'
				if ready && age <= .43 {
					// Give each fragment a different trajectory, then let gravity take over.
					seed := float64(17*i + 5*y + x)
					px += int(age * (65*math.Cos(seed) + float64(px-width/2)*2))
					py += int(age*(24*math.Sin(seed)-12) + age*age*48)
					brick = []rune("▓▒░✦")[int(seed)%4]
				}
				if px >= 0 && px < width && py >= 0 && py < len(canvas) {
					canvas[py][px] = brick
				}
			}
		}
	}
	lines := make([]string, 7)
	for i, row := range canvas {
		style := accent
		if i < 3 {
			style = gold
		}
		if i == 6 {
			style = muted
		}
		lines[i] = style.Render(string(row))
	}
	return lines
}
