package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestScanFragments(t *testing.T) {
	a := &application{phase: scanning, review: review{w: 80, h: 24, mode: modeDemo}}
	a.demo(3 * time.Second)
	frame := func(seconds float64) string {
		rows := make([]string, a.h)
		rows[7] = gold.Render("Scanning replies")
		return ansi.Strip(a.particleScreen(rows, seconds).Content)
	}
	view := frame(3)
	for _, want := range []string{"Those data centers", "consume so much water.”", "Scanning replies"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %s: %s", want, view)
		}
	}
	a.still = true
	if strings.Contains(frame(3), "Those data centers") {
		t.Fatal("fragments with motion disabled")
	}
	a.still = false
	a.phase = countdown
	if strings.Contains(frame(3), "Those data centers") {
		t.Fatal("fragments escaped scan")
	}
}

func TestFragmentWidthAndControls(t *testing.T) {
	a := &application{phase: scanning, review: review{w: 54, h: 16}}
	a.feed.text("@author.test https://example.test/ 一つ\nZürich\x1b[2J", false)
	if len(a.feed.quotes) != 1 || strings.ContainsAny(a.feed.quotes[0], "@\n\x1b:") {
		t.Fatal(a.feed.quotes)
	}
	for i := range 60 {
		rows := make([]string, a.h)
		rows[1] = "            protected"
		view := a.particleScreen(rows, float64(i)/10)
		line := strings.Split(view.Content, "\n")[1]
		if ansi.StringWidth(line) != a.w || !strings.Contains(line, "protected") {
			t.Fatal(line)
		}
	}
}

func TestQuoteFlightThreeLines(t *testing.T) {
	var feed scanFeed
	feed.text(strings.Repeat("Long reply with 日本語 and words. ", 6), false)
	rows := make([]string, 24)
	rows[18] = "Offline demo"
	frames := feed.flights(80, rows, 2)
	for y := 19; y <= 21; y++ {
		f := frames[y]
		if f.text == "" || f.x != frames[19].x || f.x < 0 || f.x+ansi.StringWidth(f.text) > 80 {
			t.Fatal(frames)
		}
	}
	if !strings.Contains(frames[21].text, "…”") {
		t.Fatal(frames)
	}
	feed.text("another message", false)
	if feed.flights(80, rows, 2.1)[19].text != frames[19].text {
		t.Fatal("quote changed mid-flight")
	}
}
