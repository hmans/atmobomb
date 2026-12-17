package main

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestScanFrames(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	a := &application{review: review{p: p, mode: "DEMO", owner: "@offline.example"}, started: time.Now().Add(-3 * time.Second)}
	a.demo(3 * time.Second)
	for _, size := range [][2]int{{32, 7}, {50, 12}, {72, 15}, {80, 24}, {120, 40}} {
		a.w, a.h = size[0], size[1]
		view := a.View()
		if !view.AltScreen || !strings.Contains(view.Content, "40%") {
			t.Fatal(view.Content)
		}
		lines := strings.Split(view.Content, "\n")
		if len(lines) > a.h {
			t.Fatal(len(lines))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > a.w {
				t.Fatal(line)
			}
		}
		if a.w == 80 {
			t.Log("\n" + ansi.Strip(view.Content))
		}
	}
	a.w, a.h = 80, 24
	a.Update(frame(a.started.Add(4 * time.Second)))
	if a.phase != revealing || a.burst.IsZero() {
		t.Fatal("missing burst")
	}
	a.burst = time.Now().Add(-800 * time.Millisecond)
	for i := range 24 {
		a.Update(frame(a.burst.Add(time.Duration(i) * time.Second / 30)))
	}
	t.Log("\n" + ansi.Strip(a.View().Content))
	if a.radius <= 0 || !strings.Contains(a.View().Content, "ready for review") {
		t.Fatal("no explosion")
	}
	a.Update(frame(a.burst.Add(2 * time.Second)))
	if a.phase != reviewing || len(a.selected) != 0 || a.approved {
		t.Fatal("unsafe review state")
	}
}

func TestStopWriteWaitsForResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &application{ctx: ctx, cancel: cancel, phase: writing, burst: time.Now()}
	_, cmd := a.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil || ctx.Err() == nil {
		t.Fatal("must wait for write result")
	}
	_, cmd = a.Update(written{n: 100, err: context.Canceled})
	if cmd == nil || a.err == nil || !strings.Contains(a.err.Error(), "100 blocks confirmed") {
		t.Fatal(a.err)
	}
}

func TestConsole(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	m := review{list: p.candidates(demoThread(), false), mode: "DEMO", p: p, owner: "@offline.example"}
	m.toggle(0)
	for _, size := range [][2]int{{32, 10}, {40, 14}, {60, 16}, {80, 24}, {120, 36}} {
		m.w, m.h = size[0], size[1]
		for _, state := range []string{"results", "detail", "confirm"} {
			m.pending = nil
			if state == "confirm" {
				m.openManifest()
			}
			m.detail = state == "detail"
			m.typed = "BL"
			v := m.View()
			if m.w == 80 {
				t.Log("\n" + ansi.Strip(v.Content))
			}
			if !strings.Contains(v.Content, "DEMO") || !strings.Contains(v.Content, "selected") {
				t.Fatal(v.Content)
			}
			if state == "confirm" && !strings.Contains(v.Content, "esc back") {
				t.Fatal(v.Content)
			}
			lines := strings.Split(v.Content, "\n")
			if len(lines) > m.h {
				t.Fatal(len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > m.w {
					t.Fatal(line)
				}
			}
		}
	}
}

func TestSimulationReceipt(t *testing.T) {
	p, _ := embeddedPolicy()
	a := &application{phase: reviewing, review: review{list: p.candidates(demoThread(), false), mode: "DEMO", p: p, w: 80, h: 24}}
	for _, ch := range "abBLOCK" {
		a.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.phase != complete || !strings.Contains(a.View().Content, "NO CHANGES") {
		t.Fatal(a.summary)
	}
}

func TestReviewIconsAndResize(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	m := review{list: p.candidates(demoThread(), false), mode: "LIVE", p: p, w: 80, h: 24}
	for _, icon := range []string{"💀", "🤖", "🖼"} {
		if !strings.Contains(m.View().Content, icon) {
			t.Fatal(icon)
		}
	}
	m.toggle(0)
	m.openManifest()
	m.typed = "BLOCK"
	if !strings.Contains(m.View().Content, "Block 1 account?") {
		t.Fatal(m.View().Content)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if next.(review).approved || next.(review).typed != "" {
		t.Fatal("hidden confirmation accepted")
	}
}

func TestLiveManifestScroll(t *testing.T) {
	m := review{mode: "LIVE", w: 80, h: 24}
	for i := range 40 {
		m.list = append(m.list, candidate{handle: strings.Repeat("x", i+1)})
	}
	m.list[39].handle = "last.example"
	for i := range m.list {
		m.toggle(i)
	}
	m.openManifest()
	for range 40 {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(review)
	}
	v := m.View().Content
	if !strings.Contains(v, "@last.example") || !strings.Contains(v, "esc back") || m.approved {
		t.Fatal(v)
	}
}

func TestConfirmationUsesReviewedOrder(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	a := &application{phase: reviewing, still: true, review: review{
		p: p, mode: modeDemo, w: 80, h: 24, list: p.candidates(demoThread(), false),
	}}
	typeKeys := func(keys string) {
		for _, key := range keys {
			a.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
		}
	}
	typeKeys("abBL")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.typed != "" || len(a.pending) != 0 || len(a.selected) != 2 {
		t.Fatal("cancel must keep only the current selection")
	}
	typeKeys("nj k b")
	ids := a.ids()
	if len(ids) != 2 || ids[0] != a.list[0].did || ids[1] != a.list[1].did {
		t.Fatalf("confirmation order: %v", ids)
	}
	typeKeys("BLOCK")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.phase != complete || a.summary != "2 selected · no changes" {
		t.Fatal(a.phase, a.summary)
	}
}
