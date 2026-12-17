package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
)

func demoThread() thread {
	var t thread
	t.Root.Author.Handle = "author.example"
	t.Root.Record.Text = "I used an AI tool to write a test today."
	for i, x := range []struct {
		handle, text, id string
		score            float64
	}{
		{"ember", "I hope you die.", "death_wish", .99},
		{"pixel", "Anyone using AI is a worthless idiot.", "ai_hostility", .96},
		{"film", "", "", 0},
		{"pixel", "I disagree with the whole approach.", "", 0},
		{"sparrow", "I disagree with the whole approach!", "", 0},
	} {
		r := reply{ParentHandle: t.Root.Author.Handle, Parent: t.Root.Record.Text, Media: x.text == "", Scores: map[string]float64{x.id: x.score}}
		if r.Media {
			r.Pictures = []picture{demoPicture()}
			r.Pictures[0].Group = "name:smileyface"
			r.Pictures[0].Meme = memeLabel{Name: "Smiley Face", Description: "A yellow smiley on a dark background."}
			r.Pictures[0].Class = imageClass{"Reaction", .92}
			r.Scores = map[string]float64{"death_wish": .01, "violence": .02, "ai_hostility": .03}
		}
		r.Post.Record.Text = x.text
		r.Post.Record.CreatedAt = time.Date(2026, 1, 1, 12, []int{0, 7, 8, 8, 25}[i], 0, 0, time.UTC).Format(time.RFC3339)
		r.Post.Author.Handle = x.handle + ".example"
		r.Post.Author.DID = "did:plc:" + x.handle
		r.Post.URI = fmt.Sprint(i)
		t.Replies = append(t.Replies, r)
	}
	return t
}

// Include a small, pre-labelled paraphrase group in the offline walkthrough.
func demoReportThread() thread {
	t := demoThread()
	theme := &themeLabel{id: "water", name: "Water use in data centers"}
	for i, text := range []string{"How much water did this use?", "What about the water needed to cool the servers?", "Those data centers consume so much water."} {
		r := reply{Theme: theme, ParentHandle: t.Root.Author.Handle, Parent: t.Root.Record.Text, Scores: map[string]float64{"ai_hostility": .05}}
		r.Post.Record.Text = text
		r.Post.Record.CreatedAt = t.Replies[i+1].Post.Record.CreatedAt
		r.Post.Author.Handle = []string{"river", "cloud", "rain"}[i] + ".example"
		r.Post.Author.DID = "did:plc:" + r.Post.Author.Handle
		r.Post.URI = fmt.Sprint(len(t.Replies))
		t.Replies = append(t.Replies, r)
	}
	t.ThemeStatus = "Themes · offline sample"
	return t
}

type options struct {
	demo, dryRun, local, all, still bool
	cached                          bool
	path, account, graphics         string
	images                          *bool
}

func newCommand() *cobra.Command {
	var o options
	cmd := &cobra.Command{
		Use:          "atmobomb [flags] <Bluesky post URL>",
		Short:        "Review direct replies to a Bluesky post and block selected accounts",
		Long:         "Review direct replies to the linked post. Live by default. Run atmobomb login first. Confirmed blocks are public. Use --dry-run to simulate. OpenRouter can incur charges even in a dry run. Use --local to skip OpenRouter.",
		Example:      "  atmobomb --demo\n  atmobomb --dry-run https://bsky.app/profile/bsky.app/post/3n4sxk6gikc2n --local",
		SilenceUsage: true, SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if o.demo {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var url string
			if len(args) > 0 {
				url = args[0]
			}
			if cmd.Flags().Changed("images") {
				v, _ := cmd.Flags().GetBool("images")
				o.images = &v
			}
			return o.run(cmd.Context(), url)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&o.demo, "demo", false, "use offline sample data")
	f.BoolVar(&o.dryRun, "dry-run", false, "simulate blocks and save a local receipt")
	f.BoolVar(&o.local, "local", false, "skip OpenRouter, still allow live blocks unless --dry-run is set")
	f.Bool("images", true, "include images in AI scoring (use --images=false for text only)")
	f.StringVar(&o.graphics, "graphics", "auto", "terminal images: auto, kitty, or blocks")
	f.BoolVar(&o.still, "no-motion", false, "disable animations and skip the demo intro")
	f.BoolVar(&o.all, "all", false, "include accounts below thresholds")
	f.BoolVar(&o.cached, "cached", false, "simulate with a saved thread, without refreshing posts or calling OpenRouter")
	cmd.PersistentFlags().StringVar(&o.path, "config", "", "read TOML settings from this file (default ./atmobomb.toml)")
	cmd.PersistentFlags().StringVar(&o.account, "account", "", "override the configured Bluesky handle")
	cmd.MarkFlagsMutuallyExclusive("demo", "cached")
	cmd.AddCommand(authCommands(&o)...)
	cmd.AddCommand(safeCommand(&o), syncCommand(&o), historyCommand(&o, false), historyCommand(&o, true))
	return cmd
}

func syncCommand(o *options) *cobra.Command {
	return &cobra.Command{
		Use: "sync", Short: "Refresh all follows and blocks from Bluesky", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := config(o.path)
			if err != nil {
				return err
			}
			handle := o.handle(p)
			if handle == "" {
				return fmt.Errorf("set handle in atmobomb.toml or pass --account")
			}
			ctx := cmd.Context()
			s, err := account(ctx, handle)
			if err != nil {
				return err
			}
			db, err := openMirror()
			if err != nil {
				return err
			}
			defer db.Close()
			cmd.Println("Reading follows and blocks…")
			g, err := s.snapshot(ctx, db, forceSync, nil)
			if err != nil {
				return err
			}
			cmd.Printf("Synced %d follows and %d blocks.\n", len(g.following), len(g.blocked))
			return nil
		},
	}
}

func (o options) handle(p policy) string {
	return cmp.Or(o.account, os.Getenv("BSKY_HANDLE"), p.Handle)
}

func (o options) mode() string {
	switch {
	case o.demo:
		return modeDemo
	case o.dryRun || o.cached:
		return modeDry
	default:
		return modeLive
	}
}

func (o options) run(parent context.Context, link string) error {
	p, err := config(o.path)
	if err != nil {
		return err
	}
	if o.images != nil {
		p.Images.Enabled = *o.images
	}
	handle := o.handle(p)
	mode := o.mode()
	var loginDID string
	if mode == modeDemo {
		handle = "offline.example"
	}
	if mode == modeLive {
		l, err := currentLogin()
		if err != nil {
			return err
		}
		if err := l.checkScopes(); err != nil {
			return err
		}
		loginDID = string(l.Session.AccountDID)
		if handle == "" {
			handle = l.Handle
		}
	}
	if handle == "" {
		return fmt.Errorf("set handle in atmobomb.toml or pass --account")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	app := &application{
		review:   review{p: p, mode: mode, owner: "@" + strings.TrimPrefix(handle, "@"), w: 80, h: 24},
		loginDID: loginDID, still: o.still, ctx: ctx, cancel: cancel, link: link, cached: o.cached, all: o.all, started: time.Now(),
	}
	switch o.graphics {
	case "", "auto":
		app.graphics.probe = probeGraphics()
	case "kitty":
		app.graphics.enabled = true
	case "blocks":
	default:
		return fmt.Errorf("--graphics must be auto, kitty, or blocks")
	}
	if o.demo {
		app.meter = &meter{limits: p.Budget}
	} else {
		app.db, err = openMirror()
		if err != nil {
			return err
		}
		defer app.db.Close()
		app.meter, err = newMeter(ctx, app.db, p.Budget)
		if err != nil {
			return err
		}
		app.library = app.db
		if !o.local && !o.cached {
			app.key = os.Getenv("OPENROUTER_API_KEY")
		}
	}
	_, err = tea.NewProgram(app).Run()
	if app.refreshDone != nil {
		cancel()
		<-app.refreshDone
	}
	if err != nil {
		return err
	}
	if app.err != nil {
		return app.err
	}
	fmt.Println(app.summary)
	if !o.demo {
		b := app.meter.read()
		fmt.Printf("OpenRouter %s incl. %s reserved · %d cached · %d unscored\n", usd(b.Run), usd(b.Held), b.Hits, b.Manual)
		if b.Stop != "" {
			fmt.Println(b.Stop)
		}
	}
	return nil
}

func main() {
	if err := newCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, clean(err.Error()))
		os.Exit(1)
	}
}
