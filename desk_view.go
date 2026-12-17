package main

import (
	"fmt"
	"math"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *desk) questionLines() []string {
	w := m.w - 4
	return strings.Split(ansi.Wrap(clean(m.question), w-4, ""), "\n")
}

func (m *desk) View() tea.View {
	if m.graphics.view != nil {
		return *m.graphics.view
	}
	return m.draw()
}

func (m *desk) draw() tea.View {
	if m.w < 32 || m.h < 10 {
		v := tea.NewView(ansi.Truncate("Resize to 32×10", max(1, m.w), ""))
		v.AltScreen = true
		return v
	}
	t := 0.0
	if !m.o.still && m.timeNow.After(m.started) {
		t = m.timeNow.Sub(m.started).Seconds()
	}
	p := m.page()
	home := len(m.stack) == 1 && m.input == nil && m.stop == nil && m.confirm == nil
	w := m.w - 4
	if home {
		w = min(w, 54)
	}
	mode := focus.Render(" " + m.o.mode() + " ")
	status := "@" + m.handle
	if m.o.mode() == modeLive {
		mode = hazard.Render(" LIVE ")
		status = "Signed in as @" + m.handle
		if m.did == "" {
			status = "Signed out"
		}
	}
	if m.o.demo {
		status = "Offline · sample data"
	} else if m.handle == "" && m.o.mode() == modeDry {
		status = "No handle set"
	}
	header := mode + "  " + replyText.Render(clean(status))
	if p.title == library {
		return m.backdrop(m.galleryRows(header, w), t, false)
	}
	title, hint := p.title, p.hint
	var lines []string
	var note string
	switch {
	case m.stop != nil:
		hint = "esc cancel"
		lines = []string{"", mint.Render(string([]rune("◐◓◑◒")[int(t*8)%4])) + "  " + clean(m.busy), ""}
	case m.confirm != nil:
		hint = "y confirm   any other key cancels"
		lines = []string{hazard.Render(" CONFIRM ")}
		lines = append(lines, m.questionLines()...)
		if len(lines) > m.h-5 {
			lines = []string{hazard.Render(" CONFIRM "), "Resize to see the full question"}
			hint = "esc cancel"
		}
	case m.input != nil:
		title = m.input.label
		hint = "enter submit   ctrl+u clear   esc back"
		r := []rune(m.input.text)
		i := m.input.cursor
		before := string(r[:i])
		after := ""
		cursor := " "
		if i < len(r) {
			cursor = string(r[i])
			after = string(r[i+1:])
		}
		before = ansi.Cut(before, max(0, ansi.StringWidth(before)-w+9), ansi.StringWidth(before))
		lines = []string{"", mint.Render("› ") + before + focus.Render(cursor) + after, ""}
	default:
		if !home {
			title += fmt.Sprintf("  %d/%d", min(p.pos+1, len(p.rows)), len(p.rows))
		}
		if len(p.rows) > 0 {
			row := p.rows[p.pos]
			switch p.title {
			case recent, history, safety:
				note = row.value
			default:
				if strings.HasPrefix(p.title, "Run #") {
					note = row.value
				}
			}
		}
		available := m.h - 8
		if !home {
			available = m.h - 4
			if m.notice != "" {
				note = m.notice
			}
			if note != "" {
				available -= min(3, len(strings.Split(ansi.Wrap(clean(note), w, ""), "\n")))
			}
		}
		n := min(len(p.rows), available)
		start := max(0, min(p.pos-n/2, len(p.rows)-n))
		for i := start; i < start+n; i++ {
			row := p.rows[i]
			label, detail := clean(row.label), clean(row.hint)
			room := w - 9
			right := min(ansi.StringWidth(detail), room/2)
			if home && w < 42 {
				right = 0
			}
			label = fit(label, room-right)
			detail = fit(detail, right)
			if i == p.pos {
				lines = append(lines, focus.Render(" › "+label+" "+detail+" "))
			} else {
				style := muted

				lines = append(lines, "   "+replyText.Render(label)+" "+style.Render(detail))
			}
		}
		if len(lines) == 0 {
			lines = []string{"", muted.Render("  No entries yet"), ""}
		}
	}
	if home && note == "" {
		note = "OpenRouter off"
		if !m.o.demo && !m.o.local && !m.o.cached && os.Getenv("OPENROUTER_API_KEY") != "" {
			note = fmt.Sprintf("OpenRouter limits · $%g/scan · $%g/day", m.p.Budget.Run, m.p.Budget.Day)
		}
		if m.o.demo {
			note = "No network · no writes"
		}
		if m.o.cached {
			note = "Cache only · no refresh"
		}
	}
	if m.notice != "" {
		note = m.notice
	}
	body := []string{header}
	ph := len(lines) + 2
	if !home {
		ph = m.h - 2
		if note != "" {
			ph -= min(3, len(strings.Split(ansi.Wrap(clean(note), w, ""), "\n")))
		}
	}
	body = append(body, panel(title, w, ph, lines)...)
	if note != "" {
		style := muted
		if m.notice != "" {
			style = gold
		}
		wrapped := strings.Split(ansi.Wrap(clean(note), w, ""), "\n")
		for _, s := range wrapped[:min(len(wrapped), max(1, min(3, m.h-len(body)-1)))] {
			body = append(body, style.Render(s))
		}
	}
	body = append(body, mint.Render(hint))
	if home && m.h-len(body) >= 7 && m.w >= titleWidth+2 {
		logo := marquee(min(66, m.w-2), min(11, m.h-len(body)), t, false)
		body = append(logo, body...)
	} else if m.h > len(body) {
		body = append([]string{accent.Render(titleWord)}, body...)
	}
	return m.backdrop(body, t, home)
}

// A key press sends two expanding rings through the fallout. Keep them
// behind the controls so the selected row never moves or flashes.
func (m *desk) backdrop(body []string, t float64, home bool) tea.View {
	w, h := m.w, m.h
	bg := make([]string, h)
	if !home {
		for i, line := range body {
			bg[i] = "  " + fit(line, w-4) + "  "
		}
		v := tea.NewView(strings.Join(bg, "\n"))
		v.AltScreen = true
		return v
	}
	if !m.o.still {
		field := fallout(w, h, t, 1.15)
		age := m.timeNow.Sub(m.kick).Seconds()
		if age >= 0 && age < .65 {
			for ring := range 2 {
				r := float64(w) * (age*1.25 - float64(ring)*.09)
				if r < 0 {
					continue
				}
				for j := range 130 {
					dy, dx := math.Sincos(float64(j)*2.4 + t)
					x, y := w/2+int(dx*r), h/2+int(dy*r*.47)
					if x >= 0 && x < w && y >= 0 && y < h {
						field[y*w+x] = blastPixel{'·', 5 - ring*2}
					}
				}
			}
		}
		bg = renderPixels(field, w, falloutColors)
	} else {
		for i := range bg {
			bg[i] = strings.Repeat(" ", w)
		}
	}
	put := func(x, y int, s string) {
		if y < 0 || y >= h {
			return
		}
		s = ansi.Truncate(s, w-x, "…")
		bg[y] = ansi.Cut(bg[y], 0, x) + s + ansi.Cut(bg[y], x+ansi.StringWidth(s), w)
	}
	top := max(0, (h-len(body))/2)
	for i, s := range body {
		width := min(w-2, ansi.StringWidth(s))
		if !home {
			width = w - 4
		}
		if home && width < 54 {
			width = min(54, w-4)
		}
		put((w-width)/2-1, top+i, " "+fit(s, width)+" ")
	}
	v := tea.NewView(strings.Join(bg, "\n"))
	v.AltScreen = true
	return v
}
