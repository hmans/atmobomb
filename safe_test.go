package main

import (
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSafeAccount(t *testing.T) {
	db := testDB(t)
	p, _ := embeddedPolicy()
	m := review{accountDID: "did:me", library: db, p: p, list: p.candidates(demoThread(), false), mode: modeDry, w: 96, h: 24, pos: 2}
	m.indexMemes("")
	m.toggle(2)
	next, _ := m.Update(tea.KeyPressMsg{Code: 's'})
	m = next.(review)
	if !m.list[2].safe || len(m.selected) != 0 || !strings.Contains(m.View().Content, "SAFE") {
		t.Fatal(m.View().Content)
	}
	m.toggle(2)
	m.memeKey("-")
	if len(m.selected) != 0 {
		t.Fatal("manual or meme selection bypassed safe list")
	}
	m.selectSuggestions()
	m.selected[2] = true
	m.confirmSelection()
	if len(m.ids()) != 2 {
		t.Fatal("stale selection bypassed safe list")
	}
	for _, owner := range []string{"did:me", "did:other"} {
		protected := map[string]bool{}
		if err := protectSafe(t.Context(), db, owner, protected); err != nil {
			t.Fatal(err)
		}
		if protected["did:plc:film"] != (owner == "did:me") {
			t.Fatal(owner, protected)
		}
	}
}

func TestSafeMenu(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.Query().Get("actor") != "me.test" {
			t.Fatal(r.URL)
		}
		return response(200, `{"did":"did:me"}`)
	})
	db, err := openMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO safe_accounts VALUES('did:me','did:target','old.test'),('did:other','did:target','other.test')"); err != nil {
		t.Fatal(err)
	}
	m := newDesk(t.Context(), options{dryRun: true, account: "me.test"}, policy{})
	m.Update(m.load(safety)())
	if len(m.page().rows) != 1 || m.page().rows[0].label != "@old.test" {
		t.Fatal(m.page(), m.notice)
	}
	m.key("enter", "")
	m.key("esc", "")
	if len(m.page().rows) != 1 {
		t.Fatal("cancel failed")
	}
	m.key("enter", "")
	m.key("y", "y")
	m.Update(m.load(safety)())
	if len(m.page().rows) != 0 {
		t.Fatal(m.page())
	}
	other := map[string]bool{}
	if err := protectSafe(t.Context(), db, "did:other", other); err != nil || !other["did:target"] {
		t.Fatal(other, err)
	}
}
