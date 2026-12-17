package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const memeRates = `{"data":{"endpoints":[{"tag":"openai","context_length":128000,"pricing":{"prompt":"0.00000015","completion":"0.0000006"}}]}}`

func memeSample() thread {
	var sample thread
	for i, hash := range []uint64{1, 1, 3, ^uint64(0)} {
		pic := demoPicture()
		pic.Hash = hash
		pic.Data = append(pic.Data, byte(hash))
		r := reply{Media: true, Pictures: []picture{pic}}
		r.Post.Author.DID = fmt.Sprint(i / 2)
		r.Post.Author.Handle = "user" + r.Post.Author.DID
		sample.Replies = append(sample.Replies, r)
	}
	return sample
}

func TestAutomaticMemes(t *testing.T) {
	p, _ := embeddedPolicy()
	db := testDB(t)
	b := testMeter(t, db, p.Budget)
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if r.Method == "GET" {
			return response(200, memeRates)
		}
		var body struct {
			Model    string
			Messages []struct{ Content []struct{ Type string } }
			Provider struct {
				Only      []string
				Fallbacks bool `json:"allow_fallbacks"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != memeModel || len(body.Messages) != 1 || len(body.Messages[0].Content) != 5 || body.Provider.Fallbacks || body.Provider.Only[0] != "openai" {
			t.Fatal(body)
		}
		content, _ := json.Marshal(map[string]memeLabel{"image_1": {"Silence, Brand!", "Laser crab"}, "image_2": {"Silence Brand", "Crab variant"}})
		return response(200, fmt.Sprintf(`{"usage":{"cost":0.001},"choices":[{"message":{"content":%q}}]}`, content))
	})
	for _, key := range []string{"fake", "", "fake"} {
		sample := memeSample()
		sample.feed = &scanFeed{}
		groups := p.Images.prepareGroups(t.Context(), db, &sample)
		if key == "" && len(sample.feed.names) == 0 {
			t.Fatal("cached names unavailable before scoring")
		}
		if len(groups) != 2 || len(groups[0].pics) != 3 {
			t.Fatal("wrong cluster order")
		}
		p.Images.organize(t.Context(), db, b, key, &sample, groups, nil)
		if len(sample.feed.names) != 2 {
			t.Fatal("missing meme particles")
		}
		m := review{p: p, w: 80, h: 24, mode: modeDemo, list: p.candidates(sample, false), thumbnails: &thumbnailStrip{}}
		m.indexMemes(sample.MemeStatus)
		if m.showMemes || len(m.memes) != 1 || len(m.memes[0].members) != 4 || len(m.memes[0].accounts) != 2 || len(m.selected) != 0 || m.list[0].score != 0 {
			t.Fatal(m.memes, sample.MemeStatus)
		}
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = next.(review)
		if !m.showMemes {
			t.Fatal("Tab did not open groups")
		}
		for _, size := range [][2]int{{32, 10}, {54, 14}, {80, 24}} {
			m.w, m.h = size[0], size[1]
			view := ansi.Strip(m.View().Content)
			if !strings.Contains(view, "╭─ Memes") || !strings.Contains(view, "╭─ Preview") || strings.Count(view, "╰─") != 2 || !strings.Contains(view, "Silence") || !strings.Contains(view, "▀") || len(strings.Split(view, "\n")) > m.h {
				t.Fatal(view)
			}
			for _, line := range strings.Split(view, "\n") {
				if ansi.StringWidth(line) > m.w {
					t.Fatal(line)
				}
			}
		}
		press := func(key rune) { next, _ := m.Update(tea.KeyPressMsg{Code: key}); m = next.(review) }
		press('-')
		if len(m.selected) != 2 || m.approved || m.pending != nil {
			t.Fatal("wrong group selection")
		}
		press(tea.KeyLeft)
		press(tea.KeyEnter)
		if m.pos != 1 || m.item != 1 || m.showMemes {
			t.Fatal("wrong reply")
		}
		press(tea.KeyTab)
		press('+')
		if !m.showMemes || len(m.selected) != 0 {
			t.Fatal("group toggle failed")
		}
	}
	if calls != 2 || b.read().Run != 1000000 || b.read().Held != 0 {
		t.Fatal(calls, b.read())
	}
}

func TestMemeFallback(t *testing.T) {
	for _, mode := range []string{"off", "local", "zero", "small", "expensive", "run", "no cost"} {
		t.Run(mode, func(t *testing.T) {
			p, _ := embeddedPolicy()
			db := testDB(t)
			key := "fake"
			switch mode {
			case "off":
				p.Images.Enabled = false
			case "zero":
				p.Images.MemeBudget = 0
			case "small":
				p.Images.MemeBudget = .01
			case "run":
				p.Budget.Run = .01
			case "local":
				key = ""
			}
			b := testMeter(t, db, p.Budget)
			calls := 0
			mock(t, func(r *http.Request) *http.Response {
				if mode == "off" || mode == "local" || mode == "zero" {
					t.Fatal("unexpected network")
				}
				if r.Method == "GET" {
					if mode == "expensive" {
						return response(200, strings.Replace(memeRates, "0.0000006", "0.000002", 1))
					}
					return response(200, memeRates)
				}
				calls++
				return response(200, "{}")
			})
			sample := memeSample()
			p.Images.organize(t.Context(), db, b, key, &sample, p.Images.prepareGroups(t.Context(), db, &sample), nil)
			if sample.Replies[0].Pictures[0].Group == "" {
				t.Fatal("local grouping missing")
			}
			if mode == "no cost" {
				if calls != 1 || b.read().Held == 0 || b.read().Stop == "" {
					t.Fatal(b.read())
				}
			} else if calls != 0 || b.read().Run != 0 {
				t.Fatal(calls, b.read())
			}
		})
	}
}
