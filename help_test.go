package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestHelpAndArming(t *testing.T) {
	p, _ := embeddedPolicy()
	m := review{p: p, mode: modeDemo, w: 80, h: 24, list: p.candidates(demoThread(), false)}
	key := func(code rune, text string) {
		next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
		m = next.(review)
	}
	typeKeys := func(s string) {
		for _, c := range s {
			key(c, string(c))
		}
	}
	typeKeys("a?nsSb")
	if !m.help || len(m.selected) != 2 || len(m.pending) != 0 {
		t.Fatal("help changed selection")
	}
	for range 30 {
		key(tea.KeyDown, "")
	}
	if !strings.Contains(m.View().Content, "CPM") {
		t.Fatal("help did not scroll")
	}
	key(tea.KeyEsc, "")
	typeKeys("bBLOCK?")
	key(tea.KeyEnter, "")
	if m.approved || m.help || m.typed != "BLOCK" {
		t.Fatal("help confirmed blocks")
	}
	for _, size := range [][2]int{{32, 10}, {59, 21}, {80, 24}, {120, 40}} {
		m.w, m.h = size[0], size[1]
		for beat := 0; beat < 32; beat++ {
			m.beat = beat
			v := ansi.Strip(m.View().Content)
			if m.w == 80 && beat == 8 {
				t.Log("\n" + v)
			}
			if !strings.Contains(v, "ENTER") || !strings.Contains(v, "esc back") || len(strings.Split(v, "\n")) > m.h {
				t.Fatal(v)
			}
			for _, line := range strings.Split(v, "\n") {
				if ansi.StringWidth(line) > m.w {
					t.Fatal(line)
				}
			}
		}
	}
	m.beat = 8
	first := strings.Join(m.codeDisplay(80), "")
	m.beat++
	if ansi.Strip(first) == ansi.Strip(strings.Join(m.codeDisplay(80), "")) {
		t.Fatal("static sparks")
	}
}

func chooseAction(t *testing.T, m *review, label string) {
	t.Helper()
	press := func(key rune) { next, _ := m.Update(tea.KeyPressMsg{Code: key}); *m = next.(review) }
	press('m')
	if !m.menu {
		t.Fatal("menu did not open")
	}
	for _, option := range m.actions() {
		if strings.HasPrefix(option.label, label) {
			press(tea.KeyEnter)
			if m.menu || m.approved || len(m.pending) > 0 {
				t.Fatal("unexpected confirmation")
			}
			return
		}
		press(tea.KeyDown)
	}
	t.Fatal("missing menu action", label)
}

func TestReviewMenu(t *testing.T) {
	p, _ := embeddedPolicy()
	m := review{p: p, w: 32, h: 10, mode: modeDemo, list: p.candidates(demoThread(), false), pos: 2}
	m.indexMemes("")
	press := func(key rune) { next, _ := m.Update(tea.KeyPressMsg{Code: key}); m = next.(review) }
	for _, key := range "sSxm" {
		press(key)
	}
	if !m.menu || m.pictureView || len(m.selected) != 0 || len(m.p.preferences) != 0 {
		t.Fatal("unexpected shortcut")
	}
	for range len(m.actions()) {
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "esc back") || len(strings.Split(view, "\n")) > m.h {
			t.Fatal(view)
		}
		press(tea.KeyDown)
	}
	press(tea.KeyEsc)
	chooseAction(t, &m, "Enlarge")
	if !m.pictureView {
		t.Fatal("image did not open")
	}
	chooseAction(t, &m, "Select group once")
	if len(m.selected) != 1 || len(m.p.preferences) != 0 {
		t.Fatal("temporary action saved")
	}
	press(tea.KeyEsc)
	chooseAction(t, &m, "Restore automatic")
	if len(m.selected) != 2 || m.selected[2] {
		t.Fatal("wrong selection")
	}
	chooseAction(t, &m, "Clear")
	if len(m.selected) != 0 {
		t.Fatal("did not clear")
	}
	chooseAction(t, &m, "Browse meme")
	if !m.showMemes {
		t.Fatal("groups did not open")
	}
	chooseAction(t, &m, "Back to accounts")
	if m.showMemes {
		t.Fatal("groups did not close")
	}
}
