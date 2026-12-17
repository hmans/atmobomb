package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m review) helpLines() []string {
	mode := "Dry run. Simulations and meme preferences stay local. No blocks will be sent."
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
	add("a switches between all eligible accounts and matches plus manual picks.")
	add("Excluded accounts include follows, blocks, safe accounts, you and the post author.")
	add("s protects the account now and on future scans.")
	add("The meter and number show the highest BAD category or image score. A dash means unscored.")
	add("HIDDEN marks replies hidden by the thread author. The review score is at least 0.50.")
	add("↑↓ move   Space select   Enter show or hide details")
	add("PgUp/PgDn scroll details   ←→ replies")
	add("i zoom image   o open post   $ costs   q quit")
	add("Ctrl+B checks your selection. Enter starts the countdown.")
	if m.mode != modeLive {
		add("After the blast, r returns to the list and u restores the selection.")
	}
	add("Esc cancels before the countdown ends.")
	add(mint.Render("Tab · Memes"))
	add("Current memes come first, then saved ones.")
	add("/ searches images. Enter sends the query to OpenRouter if enabled.")
	add("r ranks similar images locally. The top 12 show cosine similarity. Esc resets.")
	add("BAD 0–1 shows how much BAD similarity exceeds GOOD and the library average. It never selects accounts.")
	add("+ Good ignores this meme. Other categories still apply.")
	add("- Bad preselects matching accounts for review.")
	add("0 resets the rating to your config. Esc returns.")
	add(mint.Render("Tab · Thread Report"))
	add("Categories are specific to this post. + good, - bad, 0 neutral. BAD matches at 75% or higher are preselected. Your individual picks take priority.")
	add("Counts show distinct accounts per row. All bars use the same scale.")
	add("Themes group similar texts from at least three accounts. They never select accounts.")
	add("Enter filters accounts. Ctrl+B acts only on selected accounts in the filter.")
	add("Esc goes back one step. From filtered accounts, Tab goes straight to the report.")
	return lines
}

func (m review) helpPanel() []string {
	lines := m.helpLines()
	end := min(len(lines), m.helpOffset+m.h-3)
	rows := []string{m.heading()}
	rows = append(rows, lines[m.helpOffset:end]...)
	return m.footer(rows, fmt.Sprintf("↑↓ %d/%d  ? / esc back", end, len(lines)))
}
