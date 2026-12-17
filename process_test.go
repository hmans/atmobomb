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
	if !a.burst.IsZero() {
		t.Fatal("unexpected blast during review")
	}
	if a.phase != reviewing || len(a.selected) != 2 || a.selected[2] || a.approved {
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
	for n := 3; n > 0; n-- {
		if a.phase != countdown || a.remaining != n {
			t.Fatal("missing countdown", n)
		}
		a.Update(countdownTick{a.countdownStart})
	}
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
	for n := 3; n > 0; n-- {
		if a.phase != countdown || a.remaining != n {
			t.Fatal("missing countdown", n)
		}
		a.Update(countdownTick{a.countdownStart})
	}
	if a.phase != complete || a.summary != "2 selected · no changes" {
		t.Fatal(a.phase, a.summary)
	}
}

func TestOrbitFrames(t *testing.T) {
	var previous string
	for _, frame := range []struct{ seconds, charge float64 }{{0, 0}, {.4, 0}, {3.7, 0}, {4, .3}, {4.2, .9}} {
		rows := orbitFrame(frame.seconds, frame.charge)
		if len(rows) != 11 {
			t.Fatal(len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != 25 {
				t.Fatal(ansi.Strip(row))
			}
		}
		rendered := ansi.Strip(strings.Join(rows, "\n"))
		if rendered == previous {
			t.Fatal("stationary orbit")
		}
		previous = rendered
	}
}

func TestBlastLayout(t *testing.T) {
	for _, size := range [][2]int{{28, 5}, {46, 10}, {68, 13}, {76, 22}, {108, 38}} {
		w, h := size[0], size[1]
		for _, age := range []float64{0, .32, windup, .52, .85, 1.08, 1.6} {
			rows := blastRows(w, h, age, 1.1)
			if len(rows) != h {
				t.Fatalf("height %d, want %d", len(rows), h)
			}
			for _, row := range rows {
				if ansi.StringWidth(row) > w {
					t.Fatalf("overflow at %.2f: %s", age, ansi.Strip(row))
				}
			}
		}
	}
}

func TestNoMotionSkipsBlasts(t *testing.T) {
	p, _ := embeddedPolicy()
	a := &application{still: true, review: review{p: p, mode: modeDemo}}
	a.finishScan(scanned{t: demoThread()})
	if a.phase != reviewing || !a.burst.IsZero() {
		t.Fatal("scan started an animation")
	}
	_, cmd := a.finale()
	if _, ok := cmd().(tea.QuitMsg); !ok || !a.burst.IsZero() {
		t.Fatal("receipt started an animation")
	}
}

func TestLiveCountdown(t *testing.T) {
	p, _ := embeddedPolicy()
	a := &application{phase: reviewing, review: review{p: p, mode: modeLive, w: 80, h: 24, list: p.candidates(demoThread(), false)}}
	arm := func() {
		for _, key := range "abBLOCK" {
			a.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if a.phase != countdown || a.remaining != 3 || a.approved || !a.burst.IsZero() {
			t.Fatal("not counting down")
		}
	}
	arm()
	old := countdownTick{a.countdownStart}
	a.Update(old)
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.phase != reviewing || len(a.selected) != 2 || len(a.pending) != 0 || a.typed != "" {
		t.Fatal("cancel failed")
	}
	arm()
	a.Update(old)
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.remaining != 3 {
		t.Fatal("skipped countdown")
	}
	a.Update(tea.WindowSizeMsg{Width: 10, Height: 4})
	if a.phase != reviewing || len(a.pending) > 0 {
		t.Fatal("hidden countdown")
	}
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	arm()
	for n := 3; n >= 1; n-- {
		for _, size := range [][2]int{{32, 10}, {60, 16}, {80, 24}, {120, 40}} {
			a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			view := ansi.Strip(a.View().Content)
			if !strings.Contains(view, "esc abort") || !strings.Contains(view, "LIVE") || strings.Contains(view, "SIMULATION") {
				t.Fatal(view)
			}
		}
		if a.phase != countdown || a.remaining != n {
			t.Fatal("premature write")
		}
		// Inspect the transition without executing the network command.
		a.Update(countdownTick{a.countdownStart})
	}
	if a.phase != writing || !a.burst.IsZero() {
		t.Fatal("blast before confirmation")
	}
	for _, result := range []written{{}, {n: 1, err: context.Canceled}} {
		check := &application{phase: writing, review: review{mode: modeLive}}
		check.Update(result)
		if !check.burst.IsZero() || check.phase == complete {
			t.Fatal("unexpected blast")
		}
	}
	a.Update(written{n: 1})
	if a.phase != complete || a.burst.IsZero() {
		t.Fatal("missing blast")
	}
	for i := range 24 {
		a.Update(frame(a.burst.Add(time.Duration(i) * time.Second / 30)))
	}
	if a.radius <= 0 || !strings.Contains(a.View().Content, "BLOCKS CONFIRMED") {
		t.Fatal("missing receipt")
	}
}

func TestRadiationIntensity(t *testing.T) {
	for i := 1; i <= 100; i++ {
		if activity(i, 100) <= activity(i-1, 100) {
			t.Fatal(i)
		}
	}
	if ansi.Strip(geiger(48, 0, 1)) == ansi.Strip(geiger(48, 1, 1)) {
		t.Fatal("frozen trace")
	}
	for _, size := range [][2]int{{28, 18}, {52, 22}, {76, 24}, {108, 32}} {
		m := review{h: size[1], list: make([]candidate, 100)}
		for _, n := range []int{0, 1, 50, 100} {
			for _, line := range m.instruments(size[0], n) {
				if ansi.StringWidth(line) > size[0] {
					t.Fatal(ansi.Strip(line))
				}
			}
		}
	}
}

func TestCenteredScan(t *testing.T) {
	a := &application{review: review{mode: modeDemo}, started: time.Now(), still: true}
	a.demo(3 * time.Second)
	for _, size := range [][2]int{{80, 24}, {120, 40}, {171, 51}, {120, 18}, {50, 32}} {
		a.w, a.h = size[0], size[1]
		lines := strings.Split(ansi.Strip(a.View().Content), "\n")
		if len(lines) != a.h || !strings.Contains(lines[0], "DEMO") || !strings.Contains(lines[a.h-1], "quit") {
			t.Fatal("header or footer moved", size)
		}
		first, last := -1, -1
		for i := 1; i < a.h-2; i++ {
			if strings.TrimSpace(lines[i]) != "" {
				if first < 0 {
					first = i
				}
				last = i
			}
			if strings.Contains(lines[i], "40%") {
				right := a.w - ansi.StringWidth(lines[i])
				if right != (a.w-min(a.width(), 84)+1)/2 {
					t.Fatal("horizontal offset", size, right)
				}
			}
		}
		top, bottom := first-1, a.h-3-last
		if top-bottom > 1 || bottom-top > 1 {
			t.Fatal("vertical offset", size, top, bottom)
		}
	}
}
