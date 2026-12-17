package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAccountFirst(t *testing.T) {
	p, err := parsePolicy(append([]byte(string(defaults)), []byte(`
[[memes]]
name = "Silence, Brand!"
icon = "🦀"
action = "suggest"
`)...))
	if err != nil {
		t.Fatal(err)
	}
	sample := memeSample()
	for i, r := range sample.Replies {
		pic := &r.Pictures[0]
		pic.Group = "name:silencebrand"
		pic.Meme.Name = "Silence Brand"
		if i == 0 || i == 2 {
			pic.Group = "other"
			pic.Meme.Name = "Another image"
		}
	}
	sample.Replies[2].Scores = map[string]float64{"death_wish": .92, "violence": .99}
	a := &application{still: true, review: review{p: p, mode: modeDemo, w: 80, h: 24}}
	a.finishScan(scanned{t: sample}, false)
	if a.showMemes || len(a.selected) != 2 || a.approved || len(a.pending) > 0 || a.list[0].did != "1" || a.list[0].score != .99 || a.list[1].score != 0 {
		t.Fatal("wrong review state")
	}
	view := ansi.Strip(a.View().Content)
	for _, want := range []string{"Reason", "Threat of violence 99%", "+3", "🦀 Silence Brand", "×2 accounts"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %s: %s", want, view)
		}
	}
	if !strings.Contains(strings.Join(a.lines(), "\n"), "Death wish 92%") {
		t.Fatal("secondary rule missing")
	}
	if a.list[1].items[0].Pictures[0].Group != "name:silencebrand" {
		t.Fatal("weaker reply shown first")
	}
}

func TestMemePreferences(t *testing.T) {
	p, _ := embeddedPolicy()
	db := testDB(t)
	sample := memeSample()
	for _, r := range sample.Replies {
		r.Pictures[0].Group = "name:example"
		r.Pictures[0].Meme.Name = "Example"
	}
	sample.Replies[0].Scores = map[string]float64{"death_wish": .98}
	start := func(owner string, all bool) *application {
		a := &application{still: true, all: all, review: review{library: db, p: p, w: 80, h: 24}}
		a.finishScan(scanned{s: sky{did: owner}, t: sample}, false)
		return a
	}
	press := func(a *application, key rune) {
		a.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
		if a.approved || len(a.pending) != 0 || a.pictureView {
			t.Fatal("unexpected action")
		}
	}
	a := start("alice", false)
	if len(a.selected) != 1 || a.showMemes {
		t.Fatal("unexpected initial selection")
	}
	press(a, 's')
	if len(a.selected) != 2 {
		t.Fatal("group selection failed")
	}
	a = start("alice", false)
	if len(a.selected) != 1 {
		t.Fatal("temporary selection persisted")
	}
	press(a, 'S')
	if len(a.selected) != 2 || len(start("alice", false).selected) != 2 || len(start("bob", false).selected) != 1 {
		t.Fatal("preference not scoped to account")
	}
	press(a, 'x')
	if len(a.selected) != 1 || !a.selected[0] || len(start("alice", false).list) != 1 {
		t.Fatal("ignore suppressed a rule or kept an ignored image")
	}
	a = start("alice", true)
	if len(a.list) != 2 || !strings.Contains(a.list[1].reason, "Ignored · Example") {
		t.Fatal("cannot restore ignored meme")
	}
	press(a, 'x')
	if len(start("alice", false).list) != 2 {
		t.Fatal("reset failed")
	}
}

func TestImageOrder(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := memeSample()
	for i := range sample.Replies {
		r := &sample.Replies[i]
		r.Pictures[0].Group = "frequent"
		if i < 2 {
			r.Pictures[0].Group = r.Post.Author.DID + string(rune('a'+i))
		}
	}
	list := p.candidates(sample, false)
	if list[0].did != "1" || list[0].suggested() {
		t.Fatal("frequency changed selection or sort order")
	}
}
