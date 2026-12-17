package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestThreadIncremental(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	postFor := func(id string, count int) post {
		var p post
		p.URI = id
		p.CID = id
		p.Record.Text = id
		p.Author.DID = "did:" + id
		p.ReplyCount = count
		return p
	}
	root := postFor("root", 1)
	parent := postFor("parent", 1)
	leaf := postFor("leaf", 0)
	newPost := postFor("new", 0)
	endpoint := func(v any) *http.Response {
		buf, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return response(200, string(buf))
	}
	var published []string
	stage := 0
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		q := r.URL.Query()
		switch {
		case strings.HasSuffix(r.URL.Path, ".getPosts"):
			if len(q["uris"]) > 25 {
				t.Fatal("too many URIs")
			}
			if stage == 3 {
				return endpoint(obj{"posts": []post{root, parent, leaf}})
			}
			if stage == 4 {
				return response(500, "{}")
			}
			changed := leaf
			changed.ReplyCount = 1
			return endpoint(obj{"posts": []post{root, parent, changed}})
		case stage == 0 && q.Get("uri") == "root":
			return endpoint(obj{"thread": branch{root, []branch{{parent, []branch{{Post: leaf}}}}}})
		case stage == 2 && q.Get("uri") == "leaf" && q.Get("depth") == "1":
			if strings.Join(published, ",") != "parent,leaf" {
				t.Fatal("missing preview during refresh", published)
			}
			return endpoint(obj{"thread": branch{leaf, []branch{{Post: newPost}}}})
		}
		t.Fatal("unexpected branch request", r.URL)
		return nil
	})
	load := func(opts scanOptions) thread {
		tr, err := loadThread(ctx, db, "root", nil, opts)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	if tr := load(scanOptions{}); len(tr.Replies) != 2 || calls != 1 {
		t.Fatal(tr, calls)
	}
	stage = 1
	if tr := load(scanOptions{cached: true}); calls != 1 || !tr.Snapshot || tr.Cached != 2 {
		t.Fatal(tr, calls)
	}
	// Even a snapshot created in the same second must check nested replies.
	stage = 2
	if tr := load(scanOptions{onReply: func(p post) { published = append(published, p.URI) }}); len(tr.Replies) != 3 || strings.Join(published, ",") != "parent,leaf,new" || tr.Replies[2].Parent != "leaf" || tr.Cached != 2 || calls != 3 {
		t.Fatal(tr, calls)
	}
	stage = 3
	if tr := load(scanOptions{}); len(tr.Replies) != 2 || calls != 4 {
		t.Fatal(tr, calls)
	}
	stage = 4
	if _, err := loadThread(ctx, db, "root", nil, scanOptions{}); err == nil {
		t.Fatal("refresh failure hidden")
	}
	if tr := load(scanOptions{cached: true}); len(tr.Replies) != 2 {
		t.Fatal("lost prior snapshot")
	}
}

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
	for _, args := range [][]string{{"--demo", "--cached"}, {"--live", "example"}, {}} {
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
