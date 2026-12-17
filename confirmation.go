package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m review) confirmation() []string {
	if m.plan != nil {
		return m.simulationPanel(false)
	}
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
	return m.modal("Confirm", w, body)
}

func (m review) modal(title string, w int, body []string) []string {
	box := panel(title, w, len(body)+2, body)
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
	if a.plan != nil && a.burst.IsZero() {
		return a.screen(a.simulationPanel(true))
	}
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

func (m review) simulationPanel(done bool) []string {
	if m.tooSmall() {
		return []string{"Resize to 32×10", "q quit"}
	}
	p := m.plan
	w := min(52, m.width())
	center := func(s string) string { return strings.Repeat(" ", max(0, (w-4-ansi.StringWidth(s))/2)) + s }
	metric := func(label string, n int) string {
		count := fmt.Sprint(n)
		return fit(label, w-4-len(count)) + gold.Render(count)
	}
	title := "Preflight · dry run"
	if m.mode == modeDemo {
		title = "Preflight · demo"
	}
	status := "Fresh follows · cached blocks"
	if p.cached {
		status = "Cached follows and blocks"
	}
	if m.mode == modeDemo {
		status = "Offline demo"
	}
	action := focus.Render(" Enter · start ") + " Esc back"
	total := "Ready to simulate"
	if done {
		title = "Simulation complete"
		if p.id > 0 {
			title += fmt.Sprintf(" #%d", p.id)
		}
		total = "Simulated"
		status = fmt.Sprintf("%.1fs · no blocks sent", p.elapsed.Seconds())
		action = "r return  u undo  q quit"
	} else if p.ready == 0 {
		action = "Esc back"
	}
	var body []string
	if p.checking || p.failure != "" {
		text := "Checking protection…"
		if p.failure != "" {
			text = p.failure
		}
		back := "Esc back"
		if done {
			back = "r return  q quit"
		}
		body = []string{center(gold.Render(text)), center("No blocks sent."), "", center(back)}
	} else {
		body = []string{metric("Selected", len(p.targets)), metric("Already blocked", p.blocked), metric("Following", p.following), metric("Safe / other", p.safe)}
		if m.h >= 13 {
			body = append(body, ruleLine(w-4))
		}
		body = append(body, metric(mint.Render(total), p.ready))
		if m.h >= 13 {
			body = append(body, "", center(muted.Render(status)))
		}
		if m.h >= 15 && !done {
			note := "3s countdown · local history only"
			if m.mode == modeDemo {
				note = "3s countdown · no blocks sent"
			}
			body = append(body, center(note))
		}
		body = append(body, center(action))
		if m.h >= 18 {
			body = append([]string{striped(w-4, m.beat), ""}, body...)
			body = append(body, "", striped(w-4, m.beat))
		}
	}
	return m.modal(title, w, body)
}
