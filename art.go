package main

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The little fuse gremlin gets increasingly nervous at the keyboard.
func gremlin(beat int, selected, armed bool) []string {
	eyes, mouth := "◉   ◉", " ▿ "
	if selected {
		eyes = "^   ^"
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

// Five-bit scanlines for the marquee.
var glyphs = map[rune][5]int{
	'A': {14, 17, 31, 17, 17}, 'T': {31, 4, 4, 4, 4},
	'O': {14, 17, 17, 17, 14}, 'M': {17, 27, 21, 17, 17},
	'B': {30, 17, 30, 17, 30},
	'K': {17, 18, 28, 18, 17}, '!': {4, 4, 4, 0, 4},
}
