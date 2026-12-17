package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestThreadReport(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	sample.Replies = append(sample.Replies, sample.Replies[0], sample.Replies[2], sample.Replies[3])
	sample.Replies[0].Post.Record.CreatedAt = "invalid"
	r := buildReport(p, p.candidates(sample, true))
	if len(r.accounts) != 4 || r.replies != 8 || r.dated != 7 || len(r.rows) != 4 {
		t.Fatal(r)
	}
	total := 0
	for _, n := range r.activity {
		total += n
	}
	if total != 7 {
		t.Fatal(r.activity)
	}
	for _, row := range r.rows {
		want := 1
		if row.section == "Repeated replies" {
			want = 2
		}
		if len(row.hits) != want {
			t.Fatal(row.label, len(row.hits))
		}
	}
}

func TestReportFilterScope(t *testing.T) {
	p, _ := embeddedPolicy()
	a := &application{still: true, review: review{p: p, mode: modeDemo, w: 88, h: 25}}
	a.finishScan(scanned{t: demoThread()})
	press := func(key rune) { a.Update(tea.KeyPressMsg{Code: key}) }
	press(tea.KeyTab)
	press(tea.KeyTab)
	if a.stats == nil || len(a.stats.rows) != 4 {
		t.Fatal(a.View().Content)
	}
	for _, size := range [][2]int{{32, 10}, {54, 16}, {80, 24}, {160, 44}} {
		a.w, a.h = size[0], size[1]
		for i := range a.stats.rows {
			a.reportPos = i
			text := ansi.Strip(a.View().Content)
			if !strings.Contains(text, "❯") || !strings.Contains(text, "Thread Report") || strings.Count(text, "\n") >= a.h {
				t.Fatal(text)
			}
			for _, line := range strings.Split(text, "\n") {
				if ansi.StringWidth(line) > a.w {
					t.Fatal(line)
				}
			}
		}
	}
	press(tea.KeyEnter)
	if a.filter == nil || len(a.list) != 2 || a.item != 1 || !a.selected[0] {
		t.Fatal(a.View().Content)
	}
	a.Update(ctrlB())
	if len(a.pending) != 1 || a.ids()[0] != "did:plc:pixel" {
		t.Fatal(a.ids())
	}
	press(tea.KeyEsc)
	press('s')
	press(tea.KeyDown)
	press(tea.KeySpace)
	press(tea.KeyEsc)
	if a.filter != nil || a.stats == nil || a.reportPos != 3 || len(a.selected) != 2 || len(a.list) != 4 {
		t.Fatal(a.View().Content)
	}
	press(tea.KeyEsc)
	if a.stats != nil {
		t.Fatal("expected all accounts")
	}
	a.confirmSelection()
	if strings.Join(a.ids(), ",") != "did:plc:ember,did:plc:sparrow" {
		t.Fatal(a.ids())
	}
	press(tea.KeyEsc)
	press(tea.KeyTab)
	press(tea.KeyTab)
	press(tea.KeyEnter)
	press(tea.KeySpace)
	if !a.list[0].safe || a.selected[0] {
		t.Fatal("lost safe status")
	}
	press(tea.KeyTab)
	if a.stats == nil || len(a.stats.accounts) != 4 {
		t.Fatal("duplicate account")
	}
}

func TestReportWithoutMemesOrMatches(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	sample.Replies = sample.Replies[3:]
	a := &application{still: true, review: review{p: p, mode: modeDemo, w: 80, h: 24}}
	a.finishScan(scanned{t: sample})
	press := func(key rune) { a.Update(tea.KeyPressMsg{Code: key}) }
	press(tea.KeyTab)
	if a.stats == nil || len(a.stats.rows) != 1 {
		t.Fatal(a.View().Content)
	}
	press(tea.KeyEnter)
	if len(a.list) != 2 || len(a.selected) != 0 {
		t.Fatal(a.View().Content)
	}
	press(tea.KeyEsc)
	if a.stats == nil || len(a.list) != 0 {
		t.Fatal(a.View().Content)
	}
}

func TestReportBackNavigation(t *testing.T) {
	p, _ := embeddedPolicy()
	a := &application{still: true, review: review{p: p, mode: modeDemo, w: 80, h: 24}}
	a.finishScan(scanned{t: demoThread()})
	press := func(key rune) { a.Update(tea.KeyPressMsg{Code: key}) }
	press(tea.KeyDown)
	press(tea.KeyRight)
	press(tea.KeyTab)
	press(tea.KeyTab)
	press(tea.KeyDown)
	press(tea.KeyDown)
	if a.stats.rows[a.reportPos].section != imageSection {
		t.Fatal(a.View().Content)
	}
	press(tea.KeyEnter)
	if !strings.Contains(a.View().Content, "esc report") {
		t.Fatal(a.View().Content)
	}
	press(tea.KeySpace)
	press(tea.KeyEnter)
	press('i')
	if !a.pictureView {
		t.Fatal("expected zoom")
	}
	press(tea.KeyEsc)
	if a.pictureView || !a.detail {
		t.Fatal("zoom skipped details")
	}
	press(tea.KeyEsc)
	if a.detail || a.filter == nil {
		t.Fatal("details skipped filtered accounts")
	}
	press(tea.KeyEsc)
	if a.stats == nil || a.reportPos != 2 || a.filter != nil {
		t.Fatal("lost report position")
	}
	press(tea.KeyEnter)
	if !a.selected[0] {
		t.Fatal("lost selection")
	}
	press(tea.KeyEnter)
	press(tea.KeyTab)
	if a.stats == nil || a.reportPos != 2 || a.detail {
		t.Fatal("Tab did not return to report")
	}
	press(tea.KeyEsc)
	if a.stats != nil || a.pos != 1 || a.item != 1 || len(a.selected) != 3 {
		t.Fatal("lost account position or selection")
	}
}
