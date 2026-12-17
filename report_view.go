package main

import (
	"fmt"
	"strings"
)

func (m review) reportPanel(w int) []string {
	r := m.stats
	rows := []string{m.heading()}
	width := w - 4
	height := m.h - 5
	var lines []string
	if width >= 60 && height >= 11 {
		lines = append(lines, gold.Render("@"+clean(m.root.Author.Handle))+"  "+clean(m.root.Record.Text))
	}
	lines = append(lines, fmt.Sprintf("%d replies · %d accounts", r.replies, len(r.accounts)))
	if width >= 48 {
		lines[len(lines)-1] += fmt.Sprintf(" · %d in review", len(m.list))
	}
	coverage := fmt.Sprintf("%d/%d scored · %d gaps", r.scored, r.replies, m.gaps)
	if width >= 56 {
		coverage = fmt.Sprintf("%d loaded · %d excluded · ", r.replies+m.excluded, m.excluded) + coverage
	}
	lines = append(lines, muted.Render(coverage))
	if height >= 10 && width >= 60 && r.dated > 0 {
		timeline := r.timeline()
		if width >= 76 && r.dated < r.replies {
			timeline += muted.Render(fmt.Sprintf("  %d dated", r.dated))
		}
		lines = append(lines, timeline)
	}
	if height >= 13 {
		lines = append(lines, "")
	}
	var chart []string
	cursor := 0
	section := ""
	maxCount := 1
	for _, row := range r.rows {
		maxCount = max(maxCount, len(row.hits))
	}
	for i, row := range r.rows {
		if row.section != section {
			section = row.section

			if len(chart) > 0 && height >= 15 {
				chart = append(chart, "")
			}
			chart = append(chart, mint.Bold(true).Render(fit(section, width-8)+"Accounts"))
		}
		barWidth := min(36, width/3)
		if width < 40 {
			barWidth = 4
		}
		count := len(row.hits)
		fill := max(1, count*barWidth/maxCount)
		name := "  " + fit(row.label, width-barWidth-10)
		style := gold
		switch section {
		case ruleSection:
			style = accent
		case imageSection:
			style = mint
		}
		if i == m.reportPos {
			cursor = len(chart)
			name = focus.Render("❯ " + name[2:])
		}
		bar := style.Render(strings.Repeat("█", fill)) + muted.Render(strings.Repeat("─", barWidth-fill))
		chart = append(chart, name+" "+bar+fmt.Sprintf("%7d", count))
	}
	if len(chart) == 0 {
		chart = append(chart, muted.Render("No matches or repeated replies."))
	}
	room := height - len(lines)
	var preview []string
	if room >= 10 && len(r.rows) > 0 {
		row := r.rows[m.reportPos]
		h := min(7, max(4, room-len(chart)-1))
		if len(row.preview) > 0 && len(row.preview[0].Data) > 0 {
			preview = append([]string{ruleLine(width)}, m.pictureRows(row.preview, width, h)...)
		} else {
			hit := row.hits[0]
			c := r.accounts[hit.account]
			text := c.items[hit.item].Post.Record.Text
			if strings.TrimSpace(text) != "" {
				preview = []string{ruleLine(width), gold.Render("Sample  @" + clean(c.handle))}
				preview = append(preview, postExcerpt(text, width, h-1)...)
				for len(preview) < h+1 {
					preview = append(preview, "")
				}
			}
		}
	}
	room -= len(preview)
	start := max(0, min(cursor-room/2, len(chart)-room))
	lines = append(lines, chart[start:min(len(chart), start+room)]...)
	if len(preview) > 0 {
		for len(lines) < height-len(preview) {
			lines = append(lines, "")
		}
		lines = append(lines, preview...)
	}
	title := "Thread Report"
	if len(r.rows) > 0 {
		title += fmt.Sprintf("  %d/%d", m.reportPos+1, len(r.rows))
	}
	rows = append(rows, panel(title, w, height+2, lines)...)
	hint := "↑↓ move   enter filter"
	if len(r.rows) == 0 {
		hint = "No filters available"
	}
	if width >= 50 {
		hint += "   ? help   q quit"
	}
	return append(rows, mint.Render(hint), "tab / esc accounts")
}
