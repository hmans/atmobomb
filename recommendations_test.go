package main

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAccountFirst(t *testing.T) {
	p, err := parsePolicy(append([]byte(string(defaults)), []byte(`
[[memes]]
name = "Silence, Brand!"
icon = "unused-icon"
action = "suggest"
`)...))
	if err != nil {
		t.Fatal(err)
	}
	p.categories = demoCategories()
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
	a.finishScan(scanned{t: sample})
	if a.showMemes || len(a.selected) != 2 || a.approved || len(a.pending) > 0 || a.list[0].did != "1" || a.list[0].score != .99 || a.list[1].score != 0 {
		t.Fatal("wrong review state")
	}
	for _, width := range []int{32, 48, 80} {
		for range 2 {
			rows := a.accountRows(2, width-8)
			if strings.Contains(rows[0], badRating) || !strings.Contains(rows[1], badRating) || ansi.StringWidth(rows[1]) > width-8 {
				t.Fatal(rows)
			}
			a.toggle(1)
		}
	}
	if strings.Contains(a.View().Content, "· suggested") {
		t.Fatal("redundant suggestion label in account list")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	view := ansi.Strip(a.View().Content)
	if strings.Contains(view, "unused-icon") {
		t.Fatal("obsolete icon in review")
	}
	for _, want := range []string{"Threat of violence 99%", "█████", "+3", "Silence Brand", "×2 accounts"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %s: %s", want, view)
		}
	}
	if !strings.Contains(strings.Join(a.detailLines(72, 10), "\n"), "Death wish 92%") {
		t.Fatal("secondary rule missing")
	}
	if a.list[1].items[0].Pictures[0].Group != "name:silencebrand" {
		t.Fatal("weaker reply shown first")
	}
}

func TestMemePreferences(t *testing.T) {
	p, _ := samplePolicy()
	db := testDB(t)
	sample := memeSample()
	for _, r := range sample.Replies {
		r.Pictures[0].Group = "name:example"
		r.Pictures[0].Meme.Name = "Example"
	}
	sample.Replies[0].Scores = map[string]float64{"death_wish": .98}
	start := func(owner string, all bool) *application {
		a := &application{still: true, review: review{library: db, p: p, w: 80, h: 24}}
		a.finishScan(scanned{s: sky{did: owner}, t: sample})
		if !all {
			a.toggleAllAccounts()
		}
		return a
	}
	a := start("alice", false)
	if len(a.selected) != 1 || a.showMemes {
		t.Fatal("unexpected initial selection")
	}
	a.memeKey("-")
	if len(a.selected) != 2 || len(start("alice", false).selected) != 2 || len(start("bob", false).selected) != 1 {
		t.Fatal("preference not scoped to account")
	}
	a.memeKey("+")
	if len(a.selected) != 1 || !a.selected[0] || len(start("alice", false).list) != 1 {
		t.Fatal("ignore suppressed a rule or kept an ignored image")
	}
	a = start("alice", true)
	if len(a.list) != 2 || !strings.Contains(a.list[1].reason, "Ignored · Example") {
		t.Fatal("cannot restore ignored meme")
	}
	a.memeKey("0")
	if len(start("alice", false).list) != 2 {
		t.Fatal("reset failed")
	}
}

func TestImageOrder(t *testing.T) {
	p, _ := samplePolicy()
	sample := memeSample()
	for i := range sample.Replies {
		r := &sample.Replies[i]
		r.Pictures[0].Group = "frequent"
		if i < 2 {
			r.Pictures[0].Group = r.Post.Author.DID + string(rune('a'+i))
		}
	}
	list := p.candidates(sample, false)
	if list[0].did != "0" || list[0].suggested() {
		t.Fatal("frequency changed selection or sort order")
	}
}

func TestRankByHighestRule(t *testing.T) {
	p, _ := samplePolicy()
	var sample thread
	add := func(handle, rule string, score float64) {
		r := reply{Scores: map[string]float64{rule: score}}
		r.Post.Record.Text = "test"
		r.Post.Author.Handle = handle
		r.Post.Author.DID = handle
		sample.Replies = append(sample.Replies, r)
	}
	add("first", "violence", .97)
	add("second", "death_wish", .86)
	add("third", "violence", .99)
	add("fourth", "death_wish", .98)
	add("first", "death_wish", .91)
	m := review{list: p.candidates(sample, false), p: p}
	if len(m.list) != 4 {
		t.Fatal("duplicate account")
	}
	for i, want := range []string{"third", "fourth", "first", "second"} {
		c := m.list[i]
		if c.did != want {
			t.Fatal(i, c.did)
		}
		m.pos = i
		for h := 1; h <= 8; h++ {
			rows := m.accountRows(h, 76)
			view := ansi.Strip(strings.Join(rows, "\n"))
			if len(rows) != min(h, len(m.list)) || !strings.Contains(view, "❯ [ ] @"+want) {
				t.Fatal(view)
			}
			if strings.Count(view, "@") != len(rows) || !strings.Contains(view, ansi.Strip(c.indicator())) {
				t.Fatal(view)
			}
		}
	}
	m.selectSuggestions()
	m.confirmSelection()
	if strings.Join(m.ids(), ",") != "third,fourth,first,second" {
		t.Fatal(m.ids())
	}
}

func TestPreferenceMovesAccountWithSelection(t *testing.T) {
	p, _ := samplePolicy()
	sample := memeSample()
	for i, r := range sample.Replies {
		name := "one"
		if i >= 2 {
			name = "two"
		}
		r.Pictures[0].Group = "name:" + name
		r.Pictures[0].Meme.Name = name
	}
	m := review{list: p.candidates(sample, false), p: p, pos: 1, mode: modeDemo}
	m.indexMemes("")
	m.setPreference(&m.list[1].items[0].Pictures[0], "suggest")
	if m.pos != 0 || m.list[0].did != "1" || !m.selected[0] || m.selected[1] || m.groups["name:two"][0] != 0 {
		t.Fatal("lost cursor or selection during regroup")
	}
	m.setPreference(&m.list[1].items[0].Pictures[0], "suggest")
	if len(m.selected) != 2 {
		t.Fatal("stale group index")
	}
}

func TestRuleScale(t *testing.T) {
	p, _ := samplePolicy()
	sample := demoThread()
	sample.Replies[0].Scores = nil
	sample.Replies[1].Scores = map[string]float64{"violence": .12}
	sample.Replies[3].Scores = map[string]float64{"ai_hostility": .64}
	list := p.candidates(sample, true)
	if list[0].handle != "pixel.example" || list[0].suggested() || list[0].peak != .64 || list[1].peak != .03 || list[1].suggested() {
		t.Fatal("used image category or changed threshold")
	}
	for i, want := range []string{"███▎· 0.64", "▏···· 0.03", "  —       "} {
		if got := ansi.Strip(list[i].indicator()); got != want {
			t.Fatalf("%d: %q", i, got)
		}
	}
}

func TestRestoreHiddenMemeAndRateSavedMeme(t *testing.T) {
	p, _ := samplePolicy()
	db := testDB(t)
	if _, err := db.Exec(`INSERT INTO meme_preferences VALUES('alice','name:smileyface','ignore');
	INSERT INTO meme_labels VALUES('digest',0,'Silence Brand','A crab'),
	('variant',1,'Silence, Brand!','Another crab')`); err != nil {
		t.Fatal(err)
	}
	sample := demoThread()
	sample.Replies = sample.Replies[2:3]
	a := &application{still: true, review: review{p: p, library: db, w: 80, h: 24}}
	a.finishScan(scanned{s: sky{did: "alice"}, t: sample})
	a.toggleAllAccounts()
	if a.err != nil || len(a.list) != 0 || len(a.memes) != 2 || !strings.Contains(a.View().Content, "tab memes") {
		t.Fatal(a.err, a.View().Content)
	}
	press := func(code rune) { a.Update(tea.KeyPressMsg{Code: code}) }
	press(tea.KeyTab)
	press(tea.KeyDown)
	press('-')
	if !strings.Contains(a.View().Content, "A crab") || len(a.selected) != 0 {
		t.Fatal(a.View().Content)
	}
	press(tea.KeyUp)
	press('-')
	press(tea.KeyTab)
	if len(a.list) != 1 || !a.selected[0] || a.showMemes {
		t.Fatal(a.View().Content)
	}
	prefs, err := loadPreferences(db, "alice")
	if err != nil || prefs["name:smileyface"] != "suggest" || prefs["name:silencebrand"] != "suggest" {
		t.Fatal(prefs, err)
	}
}

func TestRoundedScoreShowsSource(t *testing.T) {
	p := policy{categories: []category{{"protest", "Boycott", "", "good", .75}, {"abuse", "Aggressive condemnation", "", "bad", .75}}}
	tr := warmThread("example")
	tr.Replies[0].Scores = map[string]float64{"protest": .97, "abuse": .7483}
	m := review{p: p, list: p.candidates(tr, true)}
	row := ansi.Strip(m.accountRows(1, 110)[0])
	if !strings.Contains(row, "0.75 Below 75% · Aggressive condemnation") || m.list[0].suggested() || !strings.Contains(m.list[0].items[0].summary(), "GOOD · Boycott") {
		t.Fatal(row)
	}
}
