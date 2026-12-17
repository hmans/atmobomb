package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func ctrlB() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl} }

func TestConfirmModal(t *testing.T) {
	p, _ := embeddedPolicy()
	m := review{p: p, mode: modeLive, w: 80, h: 24, list: p.candidates(demoThread(), false)}
	press := func(msg tea.KeyPressMsg) { next, _ := m.Update(msg); m = next.(review) }
	press(ctrlB())
	if len(m.pending) != 0 {
		t.Fatal("empty selection")
	}
	m.selectSuggestions()
	for _, k := range "bmBLOCK" {
		press(tea.KeyPressMsg{Code: k, Text: string(k)})
	}
	if len(m.pending) > 0 || m.approved {
		t.Fatal("old shortcuts still active")
	}
	press(tea.KeyPressMsg{Code: '?'})
	press(ctrlB())
	if !m.help || len(m.pending) > 0 {
		t.Fatal("help captured confirmation")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEsc})
	press(ctrlB())
	press(tea.KeyPressMsg{Code: tea.KeySpace})
	press(ctrlB())
	if len(m.pending) != 2 || len(m.selected) != 2 || m.approved {
		t.Fatal("confirmation must freeze selection")
	}
	for _, size := range [][2]int{{32, 10}, {59, 21}, {80, 24}, {120, 40}} {
		m.w, m.h = size[0], size[1]
		v := ansi.Strip(m.View().Content)
		for _, want := range []string{"Block 2 accounts?", "Enter", "Esc back", "public"} {
			if !strings.Contains(v, want) {
				t.Fatal(v)
			}
		}
	}
	press(tea.KeyPressMsg{Code: tea.KeyEsc})
	if len(m.pending) > 0 || m.approved {
		t.Fatal("escape did not cancel")
	}
}
