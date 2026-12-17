package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m review) bigLocks() bool { return m.h >= 21 && m.width() >= 55 }

func (m review) lockPadding() int { return min(3, max(0, (m.h-19)/4)) }

func (m review) manifestSize() int {
	height := m.h - 7
	if m.h >= 16 {
		height--
	}
	if m.bigLocks() {
		height -= 4 + 2*m.lockPadding()
	}
	return max(1, height)
}

func (m review) manifest(w, n int) []string {
	rows := []string{m.heading()}
	live := m.mode == modeLive
	action := fmt.Sprintf("Simulate %d blocks?", n)
	if n == 1 {
		action = "Simulate 1 block?"
	}
	warning := "No changes will be made."
	if live {
		action = fmt.Sprintf("Block %d accounts?", n)
		if n == 1 {
			action = "Block 1 account?"
		}
		warning = "Public blocks. No undo here."
	}
	style := focus
	if live {
		style = hazard
	}
	rows = append(rows, style.Render(fit(" "+action, w)), warning)
	if m.h >= 16 {
		note := "Selected accounts"
		if live {
			note = "Follows will be checked again."
		}
		rows = append(rows, muted.Render(note))
	}
	// Keep the action and the typed confirmation on screen at all times.
	limit := m.manifestSize()
	art := gremlin(m.beat, true, true)
	show := w >= 62 && limit >= 7
	col := w
	if show {
		col -= 19
	}
	start := min(m.page, max(0, n-limit))
	for i := range limit {
		line := ""
		if start+i < n {
			account := m.list[m.pending[start+i]]
			line = fmt.Sprintf(" %3d  @%s", start+i+1, clean(account.handle))
			if account.reason != "" && col-ansi.StringWidth(line) >= 14 {
				line += "  " + clean(account.reason)
			}
		}
		if show && i < len(art) {
			line = fit(line, col) + art[i]
		}
		rows = append(rows, line)
	}

	if n > limit {
		rows = append(rows, muted.Render("↑↓ inspect selection"))
	} else {
		rows = append(rows, muted.Render("Enter starts a 3-second countdown."))
	}
	rows = append(rows, striped(w, m.beat))
	if m.bigLocks() {
		rows = append(rows, m.codeDisplay(w)...)
	} else {
		rows = append(rows, compactCode(len(m.typed)))
	}
	button := "Type " + confirmWord + " ↵   esc back"
	if m.typed == confirmWord {
		button = hazard.Render("  ●  ENTER  T−03  ") + "  esc back"
	}
	return append(rows, m.fuses(button, w))
}

func compactCode(typed int) string {
	locks := ""
	for i, ch := range confirmWord {
		cell := " " + string(ch) + " "
		if i < typed {
			locks += focus.Render(cell)
		} else {
			locks += muted.Render("[" + string(ch) + "]")
		}
		locks += " "
	}
	return " " + locks
}

func (a *application) receiptView() tea.View {
	age := time.Since(a.burst).Seconds()
	w := a.width()
	caption := "SIMULATION   /   NO CHANGES"
	if a.mode == modeLive {
		caption = "BLUESKY   /   BLOCKS CONFIRMED"
	}
	rows := []string{focus.Render(caption), gold.Render(a.summary)}
	for i, row := range rows {
		rows[i] = strings.Repeat(" ", max(0, (w-ansi.StringWidth(row))/2)) + row
	}
	if a.burst.IsZero() {
		return a.screen(rows)
	}
	return a.screen(append(rows, blastRows(w, a.h-len(rows), age, a.radius)...))
}
