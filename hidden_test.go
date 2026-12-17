package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHiddenReplyRefresh(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	tr := warmThread("one", "two", "nested")
	tr.Root.ReplyCount = 2
	var children []obj
	for _, r := range tr.Replies {
		p := r.Post
		p.CID = "same"
		p.Record.Reply = &replyRef{}
		p.Record.Reply.Parent.URI = tr.Root.URI
		if p.URI == "nested" {
			p.Record.Reply.Parent.URI = "one"
		}
		children = append(children, obj{"post": p})
	}
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if !strings.HasSuffix(r.URL.Path, ".getPostThread") {
			t.Fatal(r.URL)
		}
		data := obj{"thread": obj{"post": tr.Root, "replies": children}}
		if calls == 1 {
			data["threadgate"] = obj{"record": obj{"hiddenReplies": []string{"one", "nested", "unavailable"}}}
		}
		raw, _ := json.Marshal(data)
		return response(200, string(raw))
	})
	for i, cached := range []bool{false, true, false, true} {
		got, err := loadThread(ctx, db, tr.Root.URI, nil, cached)
		if err != nil || len(got.Replies) != 2 || got.Replies[0].HiddenByAuthor != (i < 2) || got.Replies[1].HiddenByAuthor || calls != i/2+1 {
			t.Fatal(i, calls, got, err)
		}
	}
}

func TestHiddenScoreAndLabel(t *testing.T) {
	p, _ := embeddedPolicy()
	tr := warmThread("one/a", "one/b", "two")
	for i := range tr.Replies {
		tr.Replies[i].Scores = map[string]float64{"death_wish": .1}
	}
	tr.Replies[1].HiddenByAuthor = true
	a := application{review: review{p: p, mode: modeDry, w: 90, h: 30}}
	a.finishScan(scanned{t: tr})
	if len(a.list) != 1 || len(a.selected) != 0 || a.list[0].peak != .5 || a.list[0].items[0].Post.URI != "one/b" {
		t.Fatal("incorrect ranking or selection", a.list)
	}
	for _, width := range []int{24, 32, 55, 80, 120} {
		row := a.accountRows(1, width)[0]
		if ansi.StringWidth(row) > width || !strings.Contains(ansi.Strip(row), "0.50") || width >= 55 && !strings.Contains(ansi.Strip(row), "HIDDEN") {
			t.Fatal(width, row)
		}
	}
	for i := range a.list[0].items {
		a.item = i
		details := ansi.Strip(strings.Join(a.detailLines(70, 20), "\n"))
		if strings.Contains(details, "HIDDEN") != (i == 0) {
			t.Fatal(details)
		}
	}
	tr.Replies[1].Scores["death_wish"] = .98
	c := p.candidates(tr, false)[0]
	if !c.suggested() || c.peak != .98 || !c.hasHiddenReply {
		t.Fatal("rule overridden")
	}
	tr.Replies[1].HiddenByAuthor = false
	tr.Replies[1].Scores["death_wish"] = .1
	if len(p.candidates(tr, false)) != 0 {
		t.Fatal("stale hidden signal")
	}
}
