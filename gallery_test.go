package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestSavedGallery(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	db := testDB(t)
	images, err := cache()
	if err != nil {
		t.Fatal(err)
	}
	defer images.Close()
	if _, err = images.Exec(pictureSchema); err != nil {
		t.Fatal(err)
	}
	data := demoPicture().Data
	if _, err = images.Exec("INSERT INTO pictures VALUES(?,?,unixepoch())", []byte("url"), data); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO meme_labels VALUES(?,0,'Smile','A face'),('old',1,'Smile','Earlier version'),('expired',2,'Wave','A wave')", fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		t.Fatal(err)
	}
	p, _ := embeddedPolicy()
	rows, keys, err := savedMemes(t.Context(), db, images, p)
	if err != nil || len(rows) != 2 || len(keys) != 1 {
		t.Fatal(err, len(rows), len(keys))
	}
	m := newDesk(t.Context(), options{dryRun: true, graphics: "blocks"}, p)
	m.gallery.keys = keys
	m.showMemes(rows, nil)
	for _, size := range [][2]int{{32, 10}, {80, 24}, {210, 55}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := m.View().Content
		if !strings.Contains(view, "▀") || strings.Count(view, "\n") != m.h-1 || !strings.Contains(view, strings.Repeat("─", m.w-6)) {
			t.Fatal("missing full-size image panel", size)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if !strings.Contains(m.View().Content, "Image not in local cache") || strings.Contains(m.View().Content, "▀") {
		t.Fatal("stale preview")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if !strings.Contains(m.View().Content, "▀") {
		t.Fatal("lost cached image")
	}
	if _, err = images.Exec("UPDATE pictures SET created=0"); err != nil {
		t.Fatal(err)
	}
	if keys, err = pictureKeys(t.Context(), images); err != nil || len(keys) != 0 {
		t.Fatal("expired keys", keys, err)
	}
}

func TestMenuKittyAndEsc(t *testing.T) {
	m := newDesk(t.Context(), options{demo: true, graphics: "kitty", still: true}, policy{})
	m.load(library)
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 116, Height: 36})
	if cmd == nil {
		t.Fatal("no upload")
	}
	m.Update(cmd())
	if !strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("native image missing")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.gallery.zoom {
		t.Fatal("missing zoom")
	}
	for _, title := range []string{library, "Main menu", "Main menu"} {
		m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if m.gallery.zoom || m.page().title != title || m.quit {
			t.Fatal("escape", title)
		}
	}
	m.settings()
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, strings.Repeat("─", m.w-6)) || strings.Index(strings.Split(view, "\n")[1], "╭") != 2 {
		t.Fatal("settings not full size")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if _, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc}); cmd != nil {
		t.Fatal("esc quits")
	}
	if _, cmd = m.Update(tea.KeyPressMsg{Code: 'q'}); cmd == nil {
		t.Fatal("q should quit")
	}
}
