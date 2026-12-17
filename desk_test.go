package main

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const sampleLink = "https://bsky.app/profile/bsky.app/post/3n4sxk6gikc2n"

func TestMenuEntry(t *testing.T) {
	c := newCommand()
	if c.Args(c, nil) != nil || len(c.Commands()) != 0 {
		t.Fatal("expected a single optional post URL")
	}
	mockKeyring(t)
	m := newDesk(t.Context(), options{account: "me.test"}, policy{})
	if m.page().rows[0].label != loginPage {
		t.Fatal("missing sign in")
	}
	m.key("enter", "")
	if m.input.text != "me.test" {
		t.Fatal(m.input)
	}
	m.key("esc", "")
	m.settings()
	m.key("enter", "")
	if m.o.mode() != modeDry {
		t.Fatal("not in dry mode")
	}
	m.Update(tea.PasteMsg{Content: " " + sampleLink + "\n"})
	if m.start || m.input.text != sampleLink {
		t.Fatal("paste should wait for Enter")
	}
	m.key("ctrl+u", "")
	m.key("x", "x")
	m.key("enter", "")
	if m.input == nil || m.start || m.notice == "" {
		t.Fatal("accepted invalid URL")
	}
	m.key("ctrl+u", "")
	m.Update(tea.PasteMsg{Content: sampleLink})
	if m.key("enter", "") == nil || !m.start || m.link != sampleLink {
		t.Fatal("URL not passed to review")
	}
}
func TestLockedModeAndSettings(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	m := newDesk(t.Context(), options{dryRun: true, local: true, account: "me.test"}, p)
	m.settings()
	for _, r := range m.page().rows {
		if r.label == "Block mode" || r.label == "OpenRouter" {
			t.Fatal(r)
		}
	}
	m.key("end", "")
	m.key("enter", "")
	m.key("ctrl+u", "")
	m.edit("", "NaN")
	m.key("enter", "")
	if m.input == nil {
		t.Fatal("accepted NaN")
	}
	m.key("ctrl+u", "")
	m.edit("", "0.45")
	m.key("enter", "")
	if m.input != nil || m.p.Rules[len(p.Rules)-1].Threshold != .45 {
		t.Fatal("threshold")
	}
}
func TestDeskGeometryAndDemo(t *testing.T) {
	m := newDesk(t.Context(), options{demo: true}, policy{})
	m.started = time.Now()
	m.timeNow = m.started.Add(time.Second)
	for _, size := range [][2]int{{32, 10}, {48, 18}, {80, 24}, {120, 36}} {
		m.w, m.h = size[0], size[1]
		for _, k := range []string{"down", "?", "esc", "up"} {
			m.key(k, "")
			view := m.View()
			lines := strings.Split(view.Content, "\n")
			if !view.AltScreen || len(lines) != m.h {
				t.Fatal(size, len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) != m.w {
					t.Fatal(size, ansi.StringWidth(line), ansi.Strip(line))
				}
			}
		}
	}
	m.load(library)
	m.key("-", "-")
	if m.page().rows[0].hint != "BAD" {
		t.Fatal("rating")
	}
	m.key("/", "/")
	m.edit("", "no such template")
	m.key("enter", "")
	if len(m.page().rows) != 0 {
		t.Fatal("filter")
	}
	m.key("esc", "")
	if m.page().title != library || len(m.page().rows) == 0 {
		t.Fatal("search not reset")
	}
	m.key("esc", "")
	if len(m.stack) != 1 {
		t.Fatal("not home")
	}
	a := application{review: review{mode: modeDemo, w: 80, h: 24}}
	a.finishScan(scanned{t: demoReportThread()})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.detail {
		t.Fatal("details still open")
	}
	_, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd == nil || a.quit {
		t.Fatal("Esc should return to menu")
	}
}
func TestRecentThreads(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(cacheSchema); err != nil {
		t.Fatal(err)
	}
	if items, err := recentThreads(ctx, db, "@me", ""); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
	sample := demoThread()
	sample.Root.URI = "root"
	sample.Synced = time.Now().Unix()
	for i := range sample.Replies {
		sample.Replies[i].ParentURI = "root"
	}
	if err := saveSnapshot(ctx, db, sample); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO review_sources VALUES('@me',?,'did:a','root')", sourcePath(sampleLink)); err != nil {
		t.Fatal(err)
	}
	for _, did := range []string{"did:a", "did:b"} {
		items, err := recentThreads(ctx, db, "@me", did)
		if err != nil {
			t.Fatal(err)
		}
		if did == "did:b" && len(items) > 0 {
			t.Fatal("other account")
		}
		if did == "did:a" && (len(items) != 1 || items[0].value != sampleLink || !strings.Contains(items[0].hint, "5 replies")) {
			t.Fatal(items)
		}
	}
}
