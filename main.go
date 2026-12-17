package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func demoThread() thread {
	var t thread
	t.Root.Record.Text = "I used an AI tool to write a test today."
	for i, x := range []struct {
		handle, text, id string
		score            float64
	}{
		{"ember", "I hope you die.", "death_wish", .99},
		{"pixel", "Anyone using AI is a worthless idiot.", "ai_hostility", .96},
		{"film", "", "", 0},
		{"pixel", "I disagree with the whole approach.", "", 0},
		{"sparrow", "I worry about privacy.", "", 0},
	} {
		r := reply{Parent: t.Root.Record.Text, Media: x.text == "", Scores: map[string]float64{x.id: x.score}}
		r.Post.Record.Text = x.text
		r.Post.Author.Handle = x.handle + ".example"
		r.Post.Author.DID = "did:plc:" + x.handle
		r.Post.URI = fmt.Sprint(i)
		t.Replies = append(t.Replies, r)
	}
	return t
}

func run() error {
	still := flag.Bool("no-motion", false, "disable animation and skip the demo intro")
	demo := flag.Bool("demo", false, "use offline sample data")
	live := flag.Bool("live", false, "allow blocks after explicit confirmation")
	all := flag.Bool("all", false, "include accounts below thresholds")
	path := flag.String("config", "", "TOML configuration (default: ./atombomb.toml if present)")
	override := flag.String("account", "", "override the configured Bluesky handle")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: atombomb [options] <Bluesky post URL>\nDry run by default. Text analysis uses OpenRouter and may incur costs.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *demo && *live {
		return fmt.Errorf("demo is offline only")
	}
	if !*demo && flag.NArg() != 1 {
		flag.Usage()
		return fmt.Errorf("provide one post URL")
	}
	p, err := config(*path)
	if err != nil {
		return err
	}
	handle := cmp.Or(*override, os.Getenv("BSKY_HANDLE"), p.Handle)
	if !*demo && handle == "" {
		return fmt.Errorf("set handle in atombomb.toml or pass --account")
	}
	mode := modeDry
	if *demo {
		mode = modeDemo
		handle = "offline.example"
	} else {
		if *live {
			mode = modeLive
			if os.Getenv("BSKY_APP_PASSWORD") == "" {
				return fmt.Errorf("set BSKY_APP_PASSWORD for live mode")
			}
		}
		if os.Getenv("OPENROUTER_API_KEY") == "" {
			return fmt.Errorf("set OPENROUTER_API_KEY")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := &application{
		review: review{p: p, mode: mode, owner: "@" + strings.TrimPrefix(handle, "@"), w: 80, h: 24},
		still:  *still, ctx: ctx, cancel: cancel, link: flag.Arg(0), all: *all, started: time.Now(),
	}
	if !*demo {
		app.db, err = openMirror()
		if err != nil {
			return err
		}
		defer app.db.Close()
	}
	if _, err := tea.NewProgram(app).Run(); err != nil {
		return err
	}
	if app.err != nil {
		return app.err
	}
	fmt.Println(app.summary)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, clean(err.Error()))
		os.Exit(1)
	}
}
