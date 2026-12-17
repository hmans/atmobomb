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
	add(mint.Render("Accounts"))
	add("s protects the account now and on future scans.")
	add("0–5 blocks show the highest rule score. A dash means unscored.")
	add("↑↓ move   Space select   Enter show or hide details")
	add("PgUp/PgDn scroll details   ←→ replies")
	add("i zoom image   o open post   $ costs   q quit")
	add("Ctrl+B reviews the count. Enter starts the countdown.")
	add("Esc cancels before the countdown ends.")
	add(mint.Render("Tab · Memes"))
	add("Current memes come first, then saved ones.")
	add("/ searches images. Enter sends the query to OpenRouter if enabled.")
	add("r ranks similar images locally. The top 12 show cosine similarity. Esc resets.")
	add("BAD 0–100 shows similarity to the closest BAD example. It never selects accounts.")
	add("+ Good ignores this meme. Other rules still apply.")
	add("- Bad preselects matching accounts for review.")
	add("0 resets the rating to your config. Esc returns.")
	add(mint.Render("Tab · Thread Report"))
	add("Counts show distinct accounts per row. All bars use the same scale.")
	add("Themes group similar texts from at least three accounts. They never select accounts.")
	add("Enter filters accounts. Ctrl+B acts only on selected accounts in the filter.")
	add("Esc clears the filter. Tab reopens the report.")
	return lines
}

func (m review) helpPanel() []string {
	lines := m.helpLines()
	end := min(len(lines), m.helpOffset+m.h-3)
	rows := []string{m.heading()}
	rows = append(rows, lines[m.helpOffset:end]...)
	return m.footer(rows, fmt.Sprintf("↑↓ %d/%d  ? / esc back", end, len(lines)))
}
