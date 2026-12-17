package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const visualRates = `{"data":{"endpoints":[{"tag":"google-ai-studio","context_length":8192,"pricing":{"prompt":"0.0000002","image":"0.00000045","completion":"0","audio":"0.0000065","discount":0}}]}}`

func visualTestVector(i int) []float32 {
	x := make([]float32, visualDims)
	x[i] = 1
	return x
}

func TestImageIndexAndQueryCache(t *testing.T) {
	db := testDB(t)
	p, _ := embeddedPolicy()
	b := testMeter(t, db, p.Budget)
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if r.Method == "GET" {
			return response(200, visualRates)
		}
		if r.URL.String() != embeddingEndpoint {
			t.Fatal(r.URL)
		}
		var body struct {
			Model      string
			Dimensions int
			Input      json.RawMessage
			Provider   struct{ Only []string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != visualModel || body.Dimensions != visualDims || strings.Join(body.Provider.Only, ",") != visualProvider {
			t.Fatal(err)
		}
		var data []obj
		if string(body.Input) == `"water"` {
			data = append(data, obj{"index": 0, "embedding": visualTestVector(0)})
		} else {
			var inputs []obj
			if json.Unmarshal(body.Input, &inputs) != nil || len(inputs) != 2 || strings.Count(string(body.Input), "data:image/jpeg;base64,") != 2 {
				t.Fatal("expected two JPEGs")
			}
			for _, i := range []int{1, 0} {
				data = append(data, obj{"index": i, "embedding": visualTestVector(i)})
			}
		}
		raw, _ := json.Marshal(obj{"model": visualModel, "usage": obj{"cost": .00001}, "data": data})
		return response(200, string(raw))
	})
	for _, key := range []string{"fake", "", "fake"} {
		v := &visualIndex{ctx: t.Context(), db: db, key: key, meter: b, remaining: int64(p.Images.VectorBudget * dollar)}
		sample := memeSample()
		groups := p.Images.cluster(t.Context(), &sample)
		for _, g := range groups {
			for _, pic := range g.pics {
				pic.Group = g.digest
			}
		}
		if got := v.index(groups, nil); got != "" {
			t.Fatal("unexpected persistent status", got)
		}
		if len(v.entries) != 2 || groups[0].first().vector[0] != 1 {
			t.Fatal("missing or reordered vectors")
		}
		if query := v.query("water"); len(query) != visualDims || query[0] != 1 {
			t.Fatal(query)
		}
		sample.Replies = append(sample.Replies, reply{Theme: &themeLabel{id: "water", name: "water"}})
		v.linkThemes(&sample, groups)
		if sample.Replies[0].Theme == nil || sample.Replies[3].Theme != nil {
			t.Fatal("wrong cross-modal match")
		}
		if key != "" && calls > 4 {
			t.Fatal("duplicate requests")
		}
	}
	if calls != 4 || b.read().Run != 20000 || b.read().Images != 10000 || b.read().Held != 0 {
		t.Fatal(calls, b.read())
	}
}

func TestImageBudgetFallback(t *testing.T) {
	for _, mode := range []string{"disabled", "local", "limit", "price", "unconfirmed"} {
		t.Run(mode, func(t *testing.T) {
			db := testDB(t)
			p, _ := embeddedPolicy()
			v := &visualIndex{ctx: t.Context(), db: db, key: "fake", meter: testMeter(t, db, p.Budget), remaining: 20000000}
			switch mode {
			case "disabled":
				v.remaining = 0
			case "local":
				v.key = ""
			case "limit":
				v.meter.limits.Run = .0001
			}
			mock(t, func(r *http.Request) *http.Response {
				if mode == "price" && r.Method == "GET" {
					return response(200, strings.ReplaceAll(visualRates, "00000045", "00000046"))
				}
				if mode == "unconfirmed" {
					if r.Method == "GET" {
						return response(200, visualRates)
					}
					return response(200, "{}")
				}
				t.Fatal("unexpected API request")
				return nil
			})
			sample := memeSample()
			v.index(p.Images.cluster(t.Context(), &sample), nil)
			if mode == "unconfirmed" && v.meter.read().Held == 0 {
				t.Fatal("reservation lost")
			}
			if len(v.entries) > 0 {
				t.Fatal("invalid index")
			}
		})
	}
}

func TestMemeSearchAndVariantSafety(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	sample.Replies = sample.Replies[2:3]
	sample.Replies[0].Pictures[0].vector = visualTestVector(0)
	p.preferences = map[string]string{"other": "suggest"}
	m := review{p: p, mode: modeDemo, w: 88, h: 28, showMemes: true, list: p.candidates(sample, false), catalog: []picture{{Group: "other", Meme: memeLabel{Name: "Other"}}, {Group: "far", Meme: memeLabel{Name: "Far"}}}}
	m.visual = &visualIndex{entries: []visualEntry{
		{"a", "name:smileyface", "Smiley", visualTestVector(0)},
		{"b", "other", "Other", visualTestVector(0)},
		{"c", "far", "Far", visualTestVector(1)},
	}}
	m.indexMemes("")
	m.scoreImages()
	m.selectSuggestions()
	press := func(code rune, text string) {
		next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
		m = next.(review)
	}
	if !strings.Contains(m.View().Content, "1.00") || len(m.selected) > 0 || m.list[0].suggested() {
		t.Fatal(m.View().Content)
	}
	press('r', "r")
	if len(m.memes) != 2 || m.memes[0].pic.Group != "other" {
		t.Fatal("wrong neighbors")
	}
	press(tea.KeyEsc, "")
	if len(m.memes) != 3 {
		t.Fatal("lost catalog")
	}
	press('/', "/")
	press('q', "q")
	if m.search.text != "q" {
		t.Fatal("search swallowed shortcut")
	}
	press(tea.KeyEsc, "")
	m.rankImages("far", visualTestVector(1), "")
	if m.memes[0].pic.Group != "far" {
		t.Fatal("wrong search rank")
	}
	press('0', "0")
	if len(m.memes) != 3 || m.search.label != "" || len(m.selected) != 0 {
		t.Fatal("lost selection or stale results")
	}
}

func TestBadScorePerImage(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	sample.Replies = sample.Replies[2:3]
	pic := sample.Replies[0].Pictures[0]
	pic.vector = []float32{.6, .8}
	other := pic
	other.vector = []float32{-.8, -.6}
	sample.Replies[0].Pictures = []picture{other, pic}
	m := review{p: p, mode: modeDemo, w: 100, h: 30, list: p.candidates(sample, false), visual: &visualIndex{entries: []visualEntry{
		{"a", "first", "First", []float32{1, 0}},
		{"b", "second", "Second", []float32{0, 1}},
	}}}
	m.indexMemes("")
	m.scoreImages()
	if pic := m.list[0].items[0].Pictures[0]; pic.bad != nil {
		t.Fatal("score without BAD references")
	}
	m.setPreference(&picture{Group: "first"}, "suggest")
	m.setPreference(&picture{Group: "second"}, "suggest")
	pics := m.list[0].items[0].Pictures
	if pics[0].bad.score != 0 || pics[1].bad.score != .8 || pics[1].bad.title != "Second" {
		t.Fatal(pics[0].bad, pics[1].bad)
	}
	if !strings.Contains(m.accountRows(1, 80)[0], "0.80") || !strings.Contains(m.memeRows(80, 1)[0], "0.80") || len(m.selected) != 0 {
		t.Fatal(m.View().Content)
	}
	details := strings.Join(m.detailLines(80, 24), "\n")
	if !strings.Contains(details, "BAD score 0.00") || !strings.Contains(details, "BAD score 0.80") {
		t.Fatal(details)
	}
	m.setPreference(&picture{Group: "second"}, "")
	if pics[1].bad.score != .6 {
		t.Fatal(pics[1].bad)
	}
	m.setPreference(&picture{Group: pic.Group}, "ignore")
	if pics[1].bad != nil || len(m.selected) != 0 {
		t.Fatal("manual rating must take precedence")
	}
}
