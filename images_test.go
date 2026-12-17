package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestImageReview(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	db := testDB(t)
	pic := demoPicture()
	requests := 0
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.Host != "cdn.bsky.app" {
			t.Fatal("untrusted image URL", r.URL)
		}
		requests++
		return response(200, string(pic.Data))
	})
	sample := thread{}
	for i := range 3 {
		var r reply
		r.Media = true
		r.Post.Author.DID = fmt.Sprint(i)
		r.Pictures = []picture{{URL: "https://cdn.bsky.app/img/test"}}
		if i == 2 {
			r.Pictures[0].URL = "https://other.invalid/example"
		}
		sample.Replies = append(sample.Replies, r)
	}
	prepare := func() error {
		loader, err := p.newImageLoader(t.Context(), db, db, nil)
		if err != nil {
			return err
		}
		return loader.finish(t.Context(), &sample, nil)
	}
	if err = prepare(); err != nil {
		t.Fatal(err)
	}
	m := review{p: p, library: db, list: p.candidates(sample, false), w: 80, h: 24}
	press := func(key rune) { next, _ := m.Update(tea.KeyPressMsg{Code: key, Text: string(key)}); m = next.(review) }
	press('i')
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "▀") || !strings.Contains(v, "Image 1/1") {
		t.Fatal(v)
	}
	if _, err := db.Exec("INSERT INTO memes VALUES(?,unixepoch())", int64(m.currentPhoto().Hash)); err != nil {
		t.Fatal(err)
	}
	if err = prepare(); err != nil {
		t.Fatal(err)
	}
	if requests != 1 || !sample.Replies[1].Pictures[0].Known || !strings.Contains(p.candidates(sample, false)[0].reason, "Known meme") {
		t.Fatal("cache or fingerprint failed", requests)
	}
}

func TestBudgetConfig(t *testing.T) {
	for _, bad := range []string{"-1", "nan", "inf"} {
		if _, err := parsePolicy([]byte(strings.Replace(string(defaults), "0.25", bad, 1))); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := parsePolicy([]byte(strings.Replace(string(defaults), "max_per_run_usd", "max_per_run", 1))); err == nil {
		t.Fatal("misspelled spending cap accepted")
	}
}

func TestImageLabelAndRuleScores(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil {
		t.Fatal(err)
	}
	sample := demoThread()
	sample.Replies = sample.Replies[2:3]
	r := &sample.Replies[0]
	r.Pictures[0].Meme = memeLabel{} // Exercise the fallback without a template name.
	r.Pictures[0].Class = imageClass{"Threat", .98}
	m := review{p: p, list: p.candidates(sample, false), w: 80, h: 24, mode: modeDemo}
	if m.list[0].score != 0 {
		t.Fatal("category triggered rule selection")
	}
	for _, panel := range [][]string{m.photoPanel(), m.detailLines(72, 10)} {
		if !strings.Contains(ansi.Strip(strings.Join(panel, "\n")), "Threat 98%") {
			t.Fatal("missing classification")
		}
	}
	if !strings.Contains(strings.Join(m.detailLines(72, 10), "\n"), "Threat of violence 2.0%  (threshold 85.0%)") {
		t.Fatal("missing subthreshold score")
	}
	p.Images.Enabled = false
	if label := p.imageLabel(r.Pictures[0]); label != "Image AI off" {
		t.Fatal(label)
	}
}
