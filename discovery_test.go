package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

func TestDiscoverAndClassify(t *testing.T) {
	ctx, db := t.Context(), testDB(t)
	if _, err := db.Exec(cacheSchema); err != nil {
		t.Fatal(err)
	}
	p, err := embeddedPolicy()
	if err != nil || len(p.categories) != 0 {
		t.Fatal("expected no fixed categories", err)
	}
	b := testMeter(t, db, p.Budget)
	tr := warmThread("one", "two")
	calls, judgments := 0, 0
	mock(t, func(r *http.Request) *http.Response {
		if r.Method == "GET" {
			return response(200, memeRates)
		}
		switch r.URL.String() {
		case memeEndpoint:
			calls++
			content := `{"categories":[{"name":"Insults","instructions":"Direct insult","rating":"bad"},{"name":"Questions","instructions":"Asks a question","rating":"neutral"}]}`
			return response(200, fmt.Sprintf(`{"usage":{"cost":0.0001},"choices":[{"message":{"content":%q}}]}`, content))
		case decisions:
			judgments++
			var req struct{ Questions obj }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Questions) != 2 {
				t.Fatal(err, req)
			}
			answers := obj{}
			for k := range req.Questions {
				answers[k] = obj{"type": "noul", "noul": .9}
			}
			raw, _ := json.Marshal(obj{"usage": obj{"cost": .000001}, "answers": answers})
			return response(200, string(raw))
		default:
			t.Fatal(r.URL)
			return nil
		}
	})
	run := func() { p.discover(ctx, db, b, &tr, "me", "fake", int64(p.ThemeBudget*dollar)) }
	p.discover(ctx, db, b, &tr, "me", "fake", 1)
	if calls != 0 {
		t.Fatal("spent beyond category budget")
	}
	run()
	if len(tr.categories) != 2 {
		t.Fatal(tr.discoveryStatus)
	}
	p.categories = tr.categories
	for range 2 {
		scores, err := p.decide(ctx, db, b, "fake", "post", tr.Replies[0])
		if err != nil || len(scores) != 2 {
			t.Fatal(scores, err)
		}
		p.categories[0].Rating = "good"
	}
	tr = warmThread("one", "two", "three")
	run()
	if calls != 1 || judgments != 1 || len(tr.categories) != 2 || tr.categories[0].Rating != "bad" {
		t.Fatal(calls, judgments, tr.categories)
	}
	p.discover(ctx, db, b, &tr, "other", "", 0)
	if len(tr.categories) != 0 {
		t.Fatal("cross-account leak")
	}
	for i := range 20 {
		tr.Replies = append(tr.Replies, warmThread(fmt.Sprint(i)).Replies...)
	}
	run()
	if calls != 2 {
		t.Fatal("no refresh", calls)
	}
	p.Guidance = ""
	run()
	if calls != 3 || len(tr.categories) != 2 || tr.categories[0].Rating != "neutral" {
		t.Fatal(calls, tr.categories)
	}
}

func TestDiscoverySample(t *testing.T) {
	tr := warmThread("rare", "repeat", "repeat")
	tr.Replies[0].Pictures = []picture{{Meme: memeLabel{Name: "Poster"}}}
	for i := range 80 {
		r := warmThread(fmt.Sprint(i)).Replies[0]
		r.Theme = &themeLabel{id: r.Post.URI}
		tr.Replies = append(tr.Replies, r)
	}
	samples := discoverySample(&tr, true)
	if len(samples) != 32 || samples[1].Image != "Poster" || samples[2].Count != 2 || samples[3].Text != "rare" {
		t.Fatal(samples)
	}
	for _, s := range discoverySample(&tr, false) {
		if s.Image != "" {
			t.Fatal(s)
		}
	}
}

func TestRateThreadCategory(t *testing.T) {
	db := testDB(t)
	tr := warmThread("a/1", "a/2", "b", "c", "safe", "other")
	tr.categories = []category{{"x", "First", "First", "neutral", .75}, {"y", "Second", "Second", "neutral", .75}}
	for i, score := range []float64{.99, .81, .9, 0, .8, .2} {
		tr.Replies[i].Scores = map[string]float64{"x": score}
		if i == 0 || i == 3 {
			tr.Replies[i].Scores["y"] = .85
		}
	}
	m := review{library: db, mode: modeDry}
	if err := m.loadScan(scanned{t: tr, s: sky{did: "me"}}, true); err != nil {
		t.Fatal(err)
	}
	m.selectSuggestions()
	if len(m.list) != 5 || len(m.selected) != 0 {
		t.Fatal(m.list)
	}
	for i, c := range m.list {
		if c.did == "did:safe" {
			m.list[i].safe = true
		}
	}
	m.openReport()
	vote := func(id, key string, n int) {
		t.Helper()
		for i, r := range m.stats.rows {
			if r.key != id {
				continue
			}
			m.reportPos = i
			m.reportKey(key)
			if len(m.selected) != n || m.stats.rows[m.reportPos].key != id {
				t.Fatal(id, key, m.selected, m.stats.notice)
			}
			for j := range m.selected {
				if m.list[j].safe {
					t.Fatal("safe selected")
				}
			}
			return
		}
		t.Fatal("missing", id)
	}
	vote("x", "-", 2)
	if m.list[0].peak != .99 {
		t.Fatal(m.list[0])
	}
	vote("y", "-", 3)
	vote("x", "+", 2)
	vote("y", "0", 0)
	for i, c := range m.list {
		if c.did == "did:b" {
			m.toggle(i)
		}
	}
	vote("x", "-", 2)
	vote("x", "+", 1)
	for _, owner := range []string{"me", "other"} {
		restored := review{library: db, mode: modeDry}
		if err := restored.loadScan(scanned{t: tr, s: sky{did: owner}}, true); err != nil {
			t.Fatal(err)
		}
		if (restored.p.categories[0].Rating == "good") != (owner == "me") {
			t.Fatal(owner, restored.p.categories)
		}
	}
}

func TestFirstDiscoveryAfterPreview(t *testing.T) {
	old := review{list: []candidate{{did: "known"}, {did: "manual"}}}
	old.toggle(1)
	old.toggle(1)
	m := review{p: policy{categories: demoCategories()}}
	for _, did := range []string{"known", "manual", "new"} {
		m.list = append(m.list, candidate{did: did, finding: finding{score: .99}})
	}
	m.restoreChoices(old)
	if len(m.selected) != 1 || !m.selected[0] {
		t.Fatal(m.selected)
	}
}

func TestDiscoveryFallback(t *testing.T) {
	db := testDB(t)
	p, _ := embeddedPolicy()
	tr := warmThread("one", "two")
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if r.Method == "GET" {
			return response(200, memeRates)
		}
		content := `{"categories":[{"name":"@someone","instructions":"test","rating":"bad"}]}`
		return response(200, fmt.Sprintf(`{"usage":{"cost":0.0001},"choices":[{"message":{"content":%q}}]}`, content))
	})
	p.discover(t.Context(), db, testMeter(t, db, limits{}), &tr, "me", "fake", dollar)
	if calls != 0 {
		t.Fatal("zero budget used network")
	}
	p.discover(t.Context(), db, testMeter(t, db, p.Budget), &tr, "me", "fake", dollar)
	if calls != 2 || len(tr.categories) != 0 {
		t.Fatal(calls, tr.categories)
	}
	m := review{}
	if err := m.loadScan(scanned{t: tr}, true); err != nil {
		t.Fatal(err)
	}
	m.selectSuggestions()
	if len(m.list) != 2 || len(m.selected) != 0 {
		t.Fatal(m.list)
	}
}

func TestIdenticalThemeAndCategoryShareReportRow(t *testing.T) {
	tr := demoReportThread()
	p := policy{categories: tr.categories}
	rep := buildReport(p, p.candidates(tr, true))
	for _, r := range rep.rows {
		if r.section == themeSection && r.key == "water" {
			t.Fatal("duplicate topic")
		}
	}
}
