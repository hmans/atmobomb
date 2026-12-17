package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestInlineMedia(t *testing.T) {
	p, err := embeddedPolicy()
	if err != nil || !p.Images.Enabled {
		t.Fatal(p.Images, err)
	}
	sample := demoThread()
	r := sample.Replies[2]
	r.Pictures = append(r.Pictures, r.Pictures[0])
	m := review{detail: true, mode: modeDemo, p: p, w: 80, h: 24, list: p.candidates(thread{Replies: []reply{r}}, false), thumbnails: &thumbnailStrip{}}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "▀") || !strings.Contains(view, "×2") || m.pictureView {
		t.Fatal(view)
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > m.w {
			t.Fatal(line)
		}
	}
}

func TestCommandFlags(t *testing.T) {
	cmd := newCommand()
	if err := cmd.ParseFlags([]string{"example", "--images=false", "--local"}); err != nil {
		t.Fatal(err)
	}
	images, _ := cmd.Flags().GetBool("images")
	local, _ := cmd.Flags().GetBool("local")
	if images || !local || cmd.Flags().Arg(0) != "example" {
		t.Fatal("flags after URL")
	}
	for _, args := range [][]string{{"--demo", "--cached"}, {"--live", "example"}, {"history", "--live"}, {"undo", "--live"}, {}} {
		cmd = newCommand()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Fatal(args)
		}
	}
}

func TestBlockModes(t *testing.T) {
	for _, tc := range []struct {
		opts options
		want string
	}{
		{options{}, modeLive},
		{options{local: true}, modeLive},
		{options{dryRun: true}, modeDry},
		{options{dryRun: true, local: true}, modeDry},
		{options{cached: true}, modeDry},
		{options{cached: true, dryRun: true}, modeDry},
		{options{demo: true}, modeDemo},
		{options{demo: true, dryRun: true}, modeDemo},
	} {
		if got := tc.opts.mode(); got != tc.want {
			t.Fatalf("%+v: got %s, want %s", tc.opts, got, tc.want)
		}
	}
	mockKeyring(t)
	for _, args := range [][]string{{"example"}, {"--local", "example"}, {"--dry-run", "example"}, {"example", "--dry-run", "--local"}, {"--cached", "example"}} {
		cmd := newCommand()
		cmd.SetArgs(append([]string{"--account", "test.example", "--graphics", "invalid"}, args...))
		err := cmd.Execute()
		want := "atmobomb login"
		if strings.Contains(strings.Join(args, " "), "--dry-run") || args[0] == "--cached" {
			want = "--graphics"
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestOnlyDirectReplies(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	root := post{URI: "linked", ReplyCount: 2}
	root.Record.Reply = &replyRef{}
	root.Record.Reply.Parent.URI = "ancestor"
	child := func(id, parent string) post {
		p := post{URI: id, CID: id}
		p.Author.DID = "did:" + id
		p.Record.Reply = &replyRef{}
		p.Record.Reply.Parent.URI = parent
		return p
	}
	first, second, deep := child("first", "linked"), child("second", "linked"), child("deep", "first")
	first.ReplyCount = 45
	n := 0
	mock(t, func(r *http.Request) *http.Response {
		n++
		q := r.URL.Query()
		if r.URL.Path != "/xrpc/app.bsky.feed.getPostThread" || q.Get("uri") != "linked" || q.Get("depth") != "1" || q.Get("parentHeight") != "0" {
			t.Fatal("unexpected traversal", r.URL)
		}
		if n == 3 {
			return response(500, "{}")
		}
		if n == 2 {
			second = child("replacement", "linked")
		}
		children := []obj{{"post": first, "replies": []obj{{"post": deep}}}, {"post": second}, {"post": first}, {"post": deep}}
		data, _ := json.Marshal(obj{"thread": obj{"post": root, "replies": children}})
		return response(200, string(data))
	})
	load := func(cached bool) thread {
		tr, err := loadThread(ctx, db, "linked", nil, cached)
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.Replies) != 2 || tr.Gaps != 0 || tr.Replies[0].Post.URI != "first" || tr.Replies[1].Post.URI != second.URI {
			t.Fatal("indirect or missing reply", tr)
		}
		for _, r := range tr.Replies {
			if r.ParentURI != "linked" {
				t.Fatal("wrong parent")
			}
		}
		return tr
	}
	load(false)
	if tr := load(true); n != 1 || !tr.Snapshot || tr.Cached != 2 {
		t.Fatal("cache miss")
	}
	if tr := load(false); n != 2 || tr.Cached != 1 {
		t.Fatal("missed replacement at unchanged count")
	}
	if _, err := loadThread(ctx, db, "linked", nil, false); err == nil {
		t.Fatal("refresh failure hidden")
	}
	load(true)
	if n != 3 {
		t.Fatal(n)
	}
}

func TestOldSnapshotDropsNestedReplies(t *testing.T) {
	ctx, db := t.Context(), testDB(t)
	if _, err := readSnapshot(ctx, db, "root"); err != nil {
		t.Fatal(err)
	}
	old := warmThread("direct", "nested", "deep")
	old.Root.ReplyCount = 1
	old.Gaps = 9
	old.Replies[1].ParentURI = "direct"
	old.Replies[2].ParentURI = "nested"
	if err := saveSnapshot(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	tr, err := loadThread(ctx, db, "root", nil, true)
	if err != nil || len(tr.Replies) != 1 || tr.Cached != 1 || tr.Replies[0].Post.URI != "direct" || tr.Gaps != 0 {
		t.Fatal("old cache leaked descendants", err)
	}
}
