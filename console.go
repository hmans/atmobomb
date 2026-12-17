package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *review) flash(s string) { m.feedback = s; m.until = time.Now().Add(1800 * time.Millisecond) }

func (m review) heading() string {
	if m.h < 18 && len(m.pending) == 0 && !m.pictureView && m.feedback != "" && time.Now().Before(m.until) {
		return gold.Render(m.feedback)
	}
	label := fmt.Sprintf("%d/%d selected", len(m.selected), len(m.list))
	if m.gaps > 0 {
		label += fmt.Sprintf(" · %d gaps", m.gaps)
	}
	if m.mode != modeDemo && m.meter != nil && m.width() >= 46 {
		stat := m.meter.read()
		label = usd(stat.Run) + "  " + label
	}
	return m.header(label)
}

// Keep navigation in the same place as the reply length changes.
func (m review) footer(rows []string, help ...string) []string {
	for len(rows) < m.h-len(help)-1 {
		rows = append(rows, "")
	}
	return append(append(rows, ruleLine(m.width())), help...)
}

func (m review) rosterHeader() []string {
	rows := []string{m.heading()}
	if m.h < 18 && m.refreshStatus == "" {
		return rows
	}
	note := ""
	if m.savedAt != "" {
		note = "Saved " + m.savedAt
	}
	if m.showMemes && m.memeStatus != "" {
		note = m.memeStatus
	}
	if m.refreshStatus != "" {
		note = strings.TrimPrefix(note+" · "+m.refreshStatus, " · ")
	}
	if m.discoveryStatus != "" && !m.showMemes {
		status := strings.TrimPrefix(note+" · "+m.discoveryStatus, " · ")
		if ansi.StringWidth(status) > m.width() && m.savedAt != "" {
			status = strings.TrimPrefix(m.refreshStatus+" · "+m.discoveryStatus, " · ")
		}
		note = status
	}
	if m.meter != nil {
		if stop := m.meter.read().Stop; stop != "" {
			note = stop + " · $ budget"
		}
	}
	if m.feedback != "" && time.Now().Before(m.until) {
		note = m.feedback
	}
	if note != "" {
		rows = append(rows, muted.Render(note))
	}
	return rows
}

func (m review) navigationHint() string {
	if m.filter != nil {
		if m.detail {
			return "esc close"
		}
		return "esc report"
	}
	if len(m.memes) > 0 {
		return "tab memes"
	}
	return "tab report"
}

func (m review) roster(w int) []string {
	rows := m.rosterHeader()
	rows = append(rows, m.reviewPanels(w, m.h-len(rows)-2)...)
	nav := "↑↓ move  space select  enter details"
	if m.detail {
		nav = "↑↓ move  space select  enter close"
	}
	actions := "ctrl+b block"
	if m.mode != modeLive {
		actions = "ctrl+b simulate"
	}
	if m.filter != nil && w >= 65 {
		actions += " shown"
	}
	actions += "  " + m.navigationHint()
	if m.filter != nil && m.detail && w >= 80 {
		actions += "  tab report"
	}
	if m.detail && len(m.list[m.pos].items) > 1 {
		nav += "  ←→ replies"
	}
	if len(m.list[m.pos].items[m.item].Pictures) > 0 {
		nav += "  i zoom"
	}
	if !m.detail && m.filter == nil {
		nav += "  esc menu"
	}
	if w >= ansi.StringWidth(nav)+8 {
		nav += "  s safe"
	}
	if m.mode != modeDemo && w >= 61 {
		actions += "  o open"
	}
	if m.mode != modeDemo && m.meter != nil && w >= 70 && m.filter == nil {
		actions += "  $ costs"
	}
	if w < 55 {
		nav = "↑↓ move  space select  ↵ details  s safe"
		if m.detail {
			nav = "↑↓ move  ↵ close  ←→ replies  s safe"
		}
	}
	if w < 45 {
		nav = "↑↓  space pick  ↵ info  quit"
		if m.detail {
			nav = "↑↓  ↵ close  ←→ reply  quit"
		}
		actions = "ctrl+b block"
		if m.mode != modeLive {
			actions = "ctrl+b test"
		}
		actions += "  " + m.navigationHint()
		return append(rows, nav, actions+"  ?")
	}
	return append(rows, mint.Render(nav), actions+"  ? help  q quit")
}

func panel(title string, w, h int, lines []string) []string {
	top := muted.Render("╭─ ") + mint.Bold(true).Render(ansi.Truncate(title, w-5, "…"))
	rows := []string{top + muted.Render(" "+strings.Repeat("─", w-ansi.StringWidth(top)-2)+"╮")}
	edge := muted.Render("│")
	for i := range h - 2 {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		rows = append(rows, edge+" "+fit(line, w-4)+" "+edge)
	}
	return append(rows, muted.Render("╰"+strings.Repeat("─", w-2)+"╯"))
}

// Keep at least one row visible above the preview.
func listPanelHeight(h, count int) int {
	return max(3, min(count+2, h/3))
}

func (m review) accountHeight(h int) int {
	if !m.detail {
		return h
	}
	return listPanelHeight(h, len(m.list))
}

func (m review) reviewPanels(w, h int) []string {
	top := m.accountHeight(h)
	title := m.accountsTitle()
	rows := panel(title, w, top, m.accountRows(top-2, w-4))
	if !m.detail {
		return rows
	}
	height := h - top - 2
	lines := m.detailLines(w-4, height)
	start := min(m.scroll, max(0, len(lines)-height))
	end := min(len(lines), start+height)
	title = "Details"
	if len(lines) > height {
		title = fmt.Sprintf("Details  %d–%d/%d", start+1, end, len(lines))
		if w >= 44 {
			title += "  ·  PgUp/PgDn scroll"
		} else {
			title = "Details  PgUp/PgDn"
		}
	}
	return append(rows, panel(title, w, h-top, lines[start:end])...)
}

func (m *review) scrollDetails(down bool) {
	if !m.detail {
		return
	}
	w := m.width()
	h := m.h - len(m.rosterHeader()) - 2
	height := h - m.accountHeight(h) - 2
	step := max(1, height-1)
	if down {
		m.scroll = min(m.scroll+step, max(0, len(m.detailLines(w-4, height))-height))
	} else {
		m.scroll = max(0, m.scroll-step)
	}
}

// A rounded BAD score can look like a match even when it falls just
// short. Show its source instead of an unrelated GOOD category.
func (m review) scoreHint(row candidate) string {
	if row.safe || row.suggested() || row.peak < .5 || row.hasHiddenReply && row.peak == hiddenReplyFloor {
		return ""
	}
	for _, e := range row.items {
		if e.peak == row.peak {
			for _, cat := range m.p.categories {
				if cat.Rating == "bad" && e.Scores[cat.ID] == row.peak && row.peak < cat.Threshold {
					return fmt.Sprintf("Below %.0f%% · %s", cat.Threshold*100, cat.Name)
				}
			}
		}
		if b := strongestBad(e.Pictures, nil); b != nil && float64(b.score) == row.peak {
			return "Similar image · " + b.title
		}
	}
	return ""
}

func (m review) accountRows(height, w int) []string {
	start := max(0, min(m.pos-height/2, len(m.list)-height))
	var rows []string
	for i := start; i < min(len(m.list), start+height); i++ {
		row := m.list[i]
		if row.score > 0 {
			row.reason = strings.TrimSuffix(row.reason, fmt.Sprintf(" %.0f%%", row.score*100))
		} else if m.filter == nil {
			if hint := m.scoreHint(row); hint != "" {
				row.reason, row.extra = hint, row.extra+1
				if row.label == "" {
					row.extra = 0
				}
			}
		}
		if m.filter != nil {
			match := m.filter.row
			evidence := row.items[match.hits[i].item]
			row.reason, row.extra, row.preferred = match.label, 0, false
			switch match.section {
			case repeatedSection, themeSection:
				if strings.TrimSpace(evidence.Post.Record.Text) == "" && len(evidence.Pictures) > 0 {
					row.reason = m.p.imageLabel(evidence.Pictures[0])
					break
				}
				row.reason = "“" + strings.Join(strings.Fields(evidence.Post.Record.Text), " ") + "”"
			}
		}
		cursor, mark := " ", "[ ]"
		if row.safe {
			mark = "   "
		} else if m.selected[i] {
			mark = "[x]"
		}
		if i == m.pos {
			cursor = "❯"
		}
		suffix := ""
		if row.extra > 0 {
			suffix = fmt.Sprintf(" +%d", row.extra)
		}
		// Reserve the same handle column for every category.
		if w < 32 {
			suffix = ""
		}
		col := min(31, (w-11)/2, w-21-len(suffix))
		name := cursor + " " + mark + " " + fit("@"+clean(row.handle), col)
		if i == m.pos {
			name = focus.Render(name)
		} else if m.selected[i] {
			name = accent.Render(name)
		}
		room := w - col - 18 - len(suffix)
		reason := clean(row.reason)
		tag := ""
		if row.hasHiddenReply {
			tag = hiddenTag
			if room < 6 {
				tag = hiddenStyle.Render("H")
			}
			room -= ansi.StringWidth(tag)
			if room > 0 {
				tag += " "
				room--
			}
			if row.reason == hiddenReplyReason {
				reason = "by thread author"
			}
		}
		if row.preferred {
			if room >= 8 {
				reason = ansi.Truncate(reason, room-4, "…") + " " + badRating
			} else {
				reason = badRating
			}
		}
		rows = append(rows, name+" "+row.indicator()+" "+tag+fit(reason, room)+muted.Render(suffix))
	}
	return rows
}

func (m review) View() tea.View {
	w := m.width()
	n := len(m.selected)
	var rows []string
	switch {
	case m.tooSmall():
		rows = []string{m.mode + " · " + fmt.Sprint(n) + " selected", "Resize to 32×10", "q quit"}
	case m.help:
		rows = m.helpPanel()
	case len(m.pending) > 0:
		rows = m.confirmation()
	case m.costs:
		rows = m.budgetPanel()
	case m.pictureView:
		rows = m.photoPanel()
	case m.stats != nil:
		rows = m.reportPanel(w)
	case m.showMemes:
		rows = m.memePanel(w)
	default:
		if len(m.list) == 0 {
			message := "No accounts to review."
			if len(m.hidden) > 0 {
				message = fmt.Sprintf("No matches. Press a to show all %d eligible accounts.", len(m.hidden))
			}
			rows = m.rosterHeader()
			body := strings.Split(ansi.Wrap(message, w-4, ""), "\n")
			rows = append(rows, panel(m.accountsTitle(), w, m.h-len(rows)-1, body)...)
			rows = append(rows, m.navigationHint()+"  esc menu  q quit")
		} else {
			rows = m.roster(w)
		}
	}

	return m.screen(rows)
}

func (m review) accountsTitle() string {
	title := "Accounts"
	if len(m.hidden) > 0 {
		title += fmt.Sprintf("  %d/%d · a show all", len(m.list), len(m.list)+len(m.hidden))
	} else if m.includeAll {
		title += fmt.Sprintf("  %d · a matches", len(m.list))
	}
	if m.excludedAccounts > 0 {
		title += fmt.Sprintf(" · %d excluded", m.excludedAccounts)
	}
	if m.filter != nil {
		title = fmt.Sprintf("Filtered · %d · %s", len(m.list), m.filter.row.label)
	}
	return title
}
