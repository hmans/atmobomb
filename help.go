package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m review) helpLines() []string {
	mode := "Dry run. No blocks will be sent. Meme preferences are saved locally."
	if m.mode == modeDemo {
		mode = "Demo. No blocks or preferences will be saved."
	}
	if m.mode == modeLive {
		mode = "Live. Confirmed blocks are public. Follows are protected."
	}
	var lines []string
	add := func(s string) { lines = append(lines, strings.Split(ansi.Wrap(s, m.width(), ""), "\n")...) }
	add(gold.Render(mode))
	add(mint.Render("1  Choose accounts"))
	add("✹ selected   ○ skipped   +2 two more reasons")
	add("↑ ↓     Move between accounts. ← → changes replies.")
	add("Enter   Read reasons. Esc returns.")
	add("Space   Select or deselect this account.")
	add(mint.Render("2  Optional actions"))
	add("m       Open the menu. Choose with ↑ ↓ and Enter.")
	add("Select group once affects only this review.")
	add("Always select and Ignore save a preference. Reset removes it.")
	add("Enlarge an image to choose another with ← →.")
	add("In meme groups, Space selects the entire group.")
	add(mint.Render("3  Confirm"))
	add("b       Check the final list. Esc returns to review.")
	add("Type BLOCK and press Enter. Esc cancels the 3s countdown.")
	add("q       Quit review without blocking.")
	add("CPM is a visual effect based on your selection.")
	return lines
}

func (m review) helpPanel() []string {
	lines := m.helpLines()
	end := min(len(lines), m.helpOffset+m.h-3)
	rows := []string{m.heading()}
	rows = append(rows, lines[m.helpOffset:end]...)
	return m.footer(rows, fmt.Sprintf("↑↓ %d/%d  ? / esc back", end, len(lines)))
}
