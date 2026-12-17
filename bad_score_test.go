package main

import (
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRelativeBadScore(t *testing.T) {
	// For a query on the first axis the first coordinate equals cosine similarity.
	entry := func(group string, sim float32) visualEntry {
		return visualEntry{group: group, title: group, vector: []float32{sim, float32(math.Sqrt(1 - float64(sim*sim)))}}
	}
	p, _ := embeddedPolicy()
	p.preferences = map[string]string{"bad": "suggest"}
	ref := []visualEntry{
		entry("bad", .9), entry("good", .8), entry("neutral", .7), entry("neutral", .3),
		entry("low", .2), entry("other", .1),
		entry("target", 1), entry("target", .9),
	}
	m := review{p: p, visual: &visualIndex{entries: ref}, mode: modeDemo}
	pic := picture{Group: "target", vector: ref[6].vector}
	m.list = []candidate{{did: "did:test", items: []evidence{{reply: reply{Pictures: []picture{pic}}}}}}
	m.indexMemes("")
	check := func(want float64) {
		t.Helper()
		b := m.list[0].items[0].Pictures[0].bad
		if b == nil || !b.relative || math.Abs(float64(b.baseline)-.5) > 1e-5 || math.Abs(float64(b.score)-want) > 1e-4 || len(m.selected) != 0 {
			t.Fatal(b, m.selected)
		}
	}
	// Mean of the five other templates is .5. The two target variants
	// are excluded and both neutral images together count exactly once.
	m.scoreImages()
	check(.8)
	m.setPreference(&picture{Group: "good"}, "ignore")
	check(.2)
	detail := m.list[0].items[0].Pictures[0].bad.details()
	for _, s := range []string{"Closest GOOD  0.80  good", "Closest BAD  0.90  bad", "Library average  0.50"} {
		if !strings.Contains(detail, s) {
			t.Fatal(detail)
		}
	}
	m.setPreference(&picture{Group: "good"}, "")
	check(.8)
}

func TestGoodCancelsBadSimilarity(t *testing.T) {
	refs := imageReferences{
		bad:  []visualEntry{{title: "bad", vector: []float32{.8, .6}}},
		good: []visualEntry{{title: "good", vector: []float32{1, 0}}},
		sum:  []float32{1.8, .6},
	}
	b := refs.match(picture{vector: []float32{1, 0}})
	if b.relative || b.score != 0 || b.goodTitle != "good" {
		t.Fatal(b)
	}
}

func TestIndistinguishableLibrary(t *testing.T) {
	m := review{visual: &visualIndex{}}
	m.p.preferences = map[string]string{"a": "suggest"}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		m.visual.entries = append(m.visual.entries, visualEntry{group: name, vector: []float32{1, 0}})
	}
	b := m.imageReferences().match(picture{vector: []float32{1, 0}})
	if !b.relative || b.score != 0 {
		t.Fatal(b)
	}
}

func TestCombinedAccountMeter(t *testing.T) {
	p, _ := embeddedPolicy()
	p.preferences = map[string]string{"ref": "suggest"}
	tr := demoThread()
	tr.Replies = tr.Replies[:3]
	tr.Replies[2].Pictures[0].vector = []float32{1, 0}
	a := &application{still: true, review: review{p: p, mode: modeDemo, w: 80, h: 24}}
	tr.visual = &visualIndex{entries: []visualEntry{
		{group: "ref", vector: []float32{1, 0}},
		{group: "good", vector: []float32{1, 0}},
	}}
	a.finishScan(scanned{t: tr})
	if a.list[0].handle != "film.example" || a.selected[0] || len(a.selected) != 2 {
		t.Fatal("display score changed preselection", a.list[0].handle, a.selected)
	}
	for _, w := range []int{24, 40, 72, 100} {
		rows := a.accountRows(3, w)
		if !strings.Contains(rows[0], "1.00") || strings.Contains(rows[0], "BAD") || !strings.Contains(rows[1], "0.99") || strings.Contains(rows[1], "99%") {
			t.Fatal(rows)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != w {
				t.Fatal(w, ansi.StringWidth(row), row)
			}
		}
	}
	a.setPreference(&picture{Group: "good"}, "ignore")
	if a.pos != 2 || a.list[2].peak != .03 || a.selected[2] || !a.selected[0] || !a.selected[1] {
		t.Fatal(a.pos, a.selected)
	}
}
