package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestConversationLayout(t *testing.T) {
	p, _ := embeddedPolicy()
	root := post{URI: "root"}
	root.Record.Text = "Thread opener"
	parent := post{URI: "parent"}
	parent.Author.Handle = "previous.test"
	parent.Record.Text = "Before the reply"
	child := post{URI: "child"}
	child.Record.Text = "Actual answer\nAnother line"
	child.Author.Handle = "writer.test"
	r := makeReply(child, parent)
	sample := thread{Root: root, Replies: []reply{r}}
	for _, gallery := range []bool{false, true} {
		if gallery {
			pic := demoPicture()
			sample.Replies[0].Pictures = []picture{pic, pic, pic, pic}
		}
		m := review{p: p, root: root, list: p.candidates(sample, true), mode: modeDry, w: 96, h: 36}
		check := func(s string, parts ...string) {
			t.Helper()
			rest := ansi.Strip(s)
			for _, part := range parts {
				_, tail, ok := strings.Cut(rest, part)
				if !ok {
					t.Fatalf("missing or misplaced %q in %s", part, ansi.Strip(s))
				}
				rest = tail
			}
		}
		details := strings.Join(m.detailLines(88, 16), "\n")
		check(details, "Thread opener", "Before the reply", "▌  @writer.test", "▌  Actual answer", "▌  Another line", "Reason", "Open on Bluesky")
		if strings.Contains(ansi.Strip(details), "https://") || !strings.Contains(details, child.link()) {
			t.Fatal("expected a compact link to the reply")
		}
		if gallery {
			check(details, "Another line", "▌", "▀", "Reason")
		}
		for _, w := range []int{32, 60, 80, 120} {
			for h := 10; h <= 40; h++ {
				m.w, m.h, m.detail = w, h, true
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) > h || !strings.Contains(ansi.Strip(strings.Join(lines[len(lines)-2:], " ")), "quit") {
					t.Fatalf("footer at %dx%d", w, h)
				}
				for _, line := range lines {
					if ansi.StringWidth(line) > w {
						t.Fatal(w, ansi.Strip(line))
					}
				}
			}
		}
	}
}

func TestBrowserOpensVisiblePost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell stub")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "captured")
	t.Setenv("CAPTURE", dest)
	t.Setenv("PATH", dir)
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$CAPTURE\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := embeddedPolicy()
	m := review{p: p, mode: modeDry, w: 80, h: 24, list: p.candidates(demoThread(), false), pos: 1, item: 1}
	m.indexMemes("")
	press := func(code rune) tea.Cmd {
		next, cmd := m.Update(tea.KeyPressMsg{Code: code})
		m = next.(review)
		return cmd
	}
	check := func(cmd tea.Cmd, want string) {
		t.Helper()
		if cmd == nil {
			t.Fatal("missing open command")
		}
		if res := cmd().(browserResult); res.err != nil {
			t.Fatal(res.err)
		}
		got, err := os.ReadFile(dest)
		if err != nil || string(got) != "https://bsky.app/profile/"+want {
			t.Fatal(string(got), err)
		}
	}
	cmd := press('o')
	press(tea.KeyLeft)
	check(cmd, "did:plc:pixel/post/3")
	check(press('o'), "did:plc:pixel/post/1")
	press(tea.KeyTab)
	check(press('o'), "did:plc:film/post/2")
	press('i')
	check(press('o'), "did:plc:film/post/2")
	m.mode = modeDemo
	if press('o') != nil {
		t.Fatal("demo opened browser")
	}
}

func TestReviewPanels(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	sample.Replies[0].Post.Record.Text = strings.Repeat("Long reply. ", 100)
	m := review{p: p, root: sample.Root, list: p.candidates(sample, false), mode: modeDry, w: 96, h: 24}
	press := func(key rune) string {
		next, _ := m.Update(tea.KeyPressMsg{Code: key})
		m = next.(review)
		return ansi.Strip(m.View().Content)
	}
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "Details") || strings.Contains(v, "Long reply") || !strings.Contains(v, "@film.example") {
		t.Fatal(v)
	}
	v := press(tea.KeyEnter)
	if !strings.Contains(v, "Long reply") || strings.Index(v, "Details") <= strings.Index(v, "@film.example") {
		t.Fatal(v)
	}
	press(tea.KeyPgDown)
	if m.scroll == 0 {
		t.Fatal("did not scroll details")
	}
	press(tea.KeyPgUp)
	if m.scroll != 0 {
		t.Fatal("did not return to first page")
	}
	for range 30 {
		v = press(tea.KeyPgDown)
	}
	if !strings.Contains(v, "Open on Bluesky") {
		t.Fatal(v)
	}
	v = press(tea.KeyDown)
	if m.pos != 1 || m.scroll != 0 || !strings.Contains(v, "Reply 1/2") || strings.Contains(v, "Long reply") {
		t.Fatal(v)
	}
	v = press(tea.KeyRight)
	if !strings.Contains(v, "Reply 2/2") {
		t.Fatal(v)
	}
	v = press(tea.KeyEnter)
	if strings.Contains(v, "Details") || !strings.Contains(v, "@film.example") {
		t.Fatal(v)
	}
}
