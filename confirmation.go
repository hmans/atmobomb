package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m review) confirmation() []string {
	n := len(m.pending)
	noun := "accounts"
	if n == 1 {
		noun = "account"
	}
	question := fmt.Sprintf("Block %d %s?", n, noun)
	note := "Blocks are public."
	button := hazard.Render(" Enter · block ")
	if m.mode != modeLive {
		question = fmt.Sprintf("Simulate %d blocks?", n)
		if n == 1 {
			question = "Simulate 1 block?"
		}
		note = "No blocks will be sent."
		button = focus.Render(" Enter · start ")
	}
	w := min(56, m.width())
	center := func(s string) string { return strings.Repeat(" ", max(0, (w-4-ansi.StringWidth(s))/2)) + s }
	body := []string{center(gold.Bold(true).Render(question)), center(note), center(muted.Render("3-second countdown")), "", center(button + " Esc back")}
	if w >= 38 && m.h >= 15 {
		body = append([]string{striped(w-4, m.beat), ""}, body...)
		body = append(body, "", striped(w-4, m.beat))
	}
	box := panel("Confirm", w, len(body)+2, body)
	rows := []string{m.heading()}
	for len(rows) < (m.h-len(box))/2 {
		rows = append(rows, "")
	}
	for _, line := range box {
		rows = append(rows, strings.Repeat(" ", (m.width()-w)/2)+line)
	}
	return rows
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
	rows = append(rows, blastRows(w, a.h-len(rows), age, a.radius)...)
	return a.particleScreen(rows, age)
}
