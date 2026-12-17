package main

import (
	"bytes"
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

func TestSafeCommand(t *testing.T) {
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
	run := func(args ...string) string {
		cmd := newCommand()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetArgs(append([]string{"safe", "--account", "me.test"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if got := run(); got != "@old.test  did:target\n" {
		t.Fatal(got)
	}
	run("remove", "did:target")
	if got := run(); got != "" {
		t.Fatal(got)
	}
	other := map[string]bool{}
	if err := protectSafe(t.Context(), db, "did:other", other); err != nil || !other["did:target"] {
		t.Fatal(other, err)
	}
}
