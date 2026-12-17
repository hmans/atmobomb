package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/harmonica"
)

const (
	connect = iota
	follows
	blocks
	fetch
	analyze
	apply
)

type report func(stage, done, total int, detail string)

func (r report) update(stage, done, total int, detail string) {
	if r != nil {
		r(stage, done, total, detail)
	}
}

// Workers publish counts. The renderer samples them once per frame, even
// when thousands of cached replies finish in quick succession.
type status struct {
	stage, done, total int
	details            [apply + 1]string
}

type tracker struct {
	mu     sync.Mutex
	status status
}

func (t *tracker) record(stage, done, total int, detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status.stage, t.status.done, t.status.total = stage, done, total
	t.status.details[stage] = detail
}

func (t *tracker) read() status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

type scanned struct {
	s   sky
	t   thread
	err error
}

type written struct {
	n   int
	err error
}

type pulse struct{}

func heartbeat() tea.Cmd {
	return tea.Tick(125*time.Millisecond, func(time.Time) tea.Msg { return pulse{} })
}

type frame time.Time

func tick() tea.Cmd { return tea.Tick(time.Second/30, func(t time.Time) tea.Msg { return frame(t) }) }

type phase uint8

const (
	scanning phase = iota
	revealing
	reviewing
	writing
	complete
)

const (
	modeLive = "LIVE"
	modeDemo = "DEMO"
	modeDry  = "DRY RUN"
)

type application struct {
	graphics graphics
	cached   bool
	review
	phase                  phase
	ctx                    context.Context
	cancel                 context.CancelFunc
	db                     *sql.DB
	server                 sky
	link, key              string
	all, still, cancelling bool
	started, burst         time.Time
	radius, velocity       float64
	progress               tracker
	summary                string
	err                    error
}

func (a *application) Init() tea.Cmd {
	cmds := []tea.Cmd{tick()}
	if a.mode != modeDemo {
		cmds = append(cmds, a.scan)
	}
	if a.graphics.probe {
		cmds = append(cmds, graphicsQuery())
	}
	return tea.Batch(cmds...)
}

func (a *application) scan() tea.Msg {
	ctx := a.ctx
	log := a.progress.record
	s, err := account(ctx, a.owner)
	if err != nil {
		return scanned{err: err}
	}
	log(connect, 0, 0, "Connected")
	g, err := s.snapshot(ctx, a.db, false, log)
	if err != nil {
		return scanned{err: err}
	}
	db, err := cache()
	if err != nil {
		return scanned{err: err}
	}
	defer db.Close()
	log(fetch, 0, 0, "Opening thread")
	uri, err := threadURI(ctx, a.link)
	if err != nil {
		return scanned{err: err}
	}
	t, err := loadThread(ctx, db, uri, log, scanOptions{cached: a.cached, live: a.mode == modeLive})
	if err != nil {
		return scanned{err: err}
	}
	g.protected[t.Root.Author.DID] = true
	replies := t.Replies[:0]
	for _, r := range t.Replies {
		if !g.protected[r.Post.Author.DID] {
			replies = append(replies, r)
		}
	}
	detail := fmt.Sprintf("%d found · %d excluded", len(t.Replies), len(t.Replies)-len(replies))
	if t.Cached > 0 && t.Cached < len(t.Replies) {
		detail = fmt.Sprintf("%d unchanged · %d new/edited", t.Cached, len(t.Replies)-t.Cached)
	}
	if t.Snapshot || t.Cached == len(t.Replies) && t.Cached > 0 {
		detail = fmt.Sprintf("%d cached · %d excluded", t.Cached, len(t.Replies)-len(replies))
	}
	log(fetch, 0, 0, detail)
	t.Replies = replies
	if err = a.p.prepareImages(ctx, db, a.db, &t, log); err != nil {
		return scanned{err: err}
	}
	log(analyze, 0, len(replies), fmt.Sprintf("0 / %d replies", len(replies)))
	err = a.p.analyze(ctx, db, a.meter, &t, a.key, log)
	if err == nil {
		a.p.Images.organize(ctx, a.db, a.meter, a.key, &t, log)
		err = ctx.Err()
	}
	return scanned{s, t, err}
}

func (a *application) finishScan(result scanned, skip bool) (tea.Model, tea.Cmd) {
	if a.cancelling {
		a.summary = "Scan cancelled. No changes."
		return a, tea.Quit
	}
	if result.err != nil {
		a.err = result.err
		return a, tea.Quit
	}
	a.server = result.s
	a.root = result.t.Root.Record.Text
	a.gaps = result.t.Gaps
	if result.t.Snapshot {
		a.savedAt = time.Unix(result.t.Synced, 0).Format("02 Jan 15:04")
	}
	a.accountDID = result.s.did
	if a.library != nil {
		prefs, err := loadPreferences(a.library, a.accountDID)
		if err != nil {
			a.err = err
			return a, tea.Quit
		}
		a.p.preferences = prefs
	}
	a.list = a.p.candidates(result.t, a.all)
	a.indexMemes(result.t.MemeStatus)
	if len(a.list) == 0 {
		a.summary = fmt.Sprintf("No candidates. %d thread gaps.", a.gaps)
		return a, tea.Quit
	}
	if skip || a.still {
		return a.startReview()
	}
	a.phase = revealing
	a.burst = time.Now()
	return a, nil
}

func (a *application) demo(elapsed time.Duration) {
	for i, d := range []string{"Connected", "12 cached", "3 cached", "5 found · 0 excluded"} {
		if elapsed >= time.Duration(i+1)*550*time.Millisecond {
			a.progress.record(i, 0, 0, d)
			a.progress.record(i+1, 0, 0, "")
		}
	}
	if elapsed >= 2200*time.Millisecond {
		n := min(5, int((elapsed-2200*time.Millisecond)/(325*time.Millisecond)))
		a.progress.record(analyze, n, 5, fmt.Sprintf("%d / 5 replies", n))
	}
}

var shock = harmonica.NewSpring(harmonica.FPS(30), 12, 0.51)

func (a *application) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if profile, ok := msg.(tea.ColorProfileMsg); ok {
		a.mono = profile.Profile <= colorprofile.ASCII
		if a.pictureView {
			a.refreshPhoto()
		}
	}
	if a.phase == reviewing {
		return a.updateReview(msg)
	}
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = v.Width, v.Height
	case scanned:
		if a.phase == scanning {
			return a.finishScan(v, false)
		}
	case written:
		if a.phase == writing {
			return a.finishWrite(v)
		}
	case tea.KeyPressMsg:
		return a.processKey(v.String())
	case frame:
		return a.animate(time.Time(v))
	}
	return a, nil
}

func (a *application) startReview() (tea.Model, tea.Cmd) {
	a.phase = reviewing
	a.selectSuggestions()
	a.thumbnails = &thumbnailStrip{}
	a.summary = "No changes."
	if a.still {
		return a, nil
	}
	return a, heartbeat()
}

func (a *application) updateReview(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(pulse); ok {
		a.beat++
		return a, heartbeat()
	}
	next, cmd := a.review.Update(msg)
	a.review = next.(review)
	if !a.approved {
		return a, cmd
	}
	ids := a.ids()
	if a.mode != modeLive {
		a.summary = fmt.Sprintf("%d selected · no changes", len(ids))
		return a.finale()
	}
	a.phase = writing
	a.started = time.Now()
	a.progress.record(connect, 0, 0, "Signing in")
	return a, tea.Batch(tick(), func() tea.Msg {
		n, err := a.server.block(a.ctx, a.db, os.Getenv("BSKY_APP_PASSWORD"), ids, a.progress.record)
		return written{n, err}
	})
}

func (a *application) finishWrite(v written) (tea.Model, tea.Cmd) {
	if v.err != nil {
		a.err = fmt.Errorf("%d blocks confirmed, check account before retrying: %w", v.n, v.err)
		return a, tea.Quit
	}
	a.summary = fmt.Sprintf("%d blocked · %d skipped", v.n, len(a.pending)-v.n)
	if v.n == 0 {
		return a, tea.Quit
	}
	return a.finale()
}

func (a *application) processKey(key string) (tea.Model, tea.Cmd) {
	if a.phase == complete {
		return a, tea.Quit
	}
	switch key {
	case "ctrl+c", "q", "esc":
		if a.phase == writing && key != "ctrl+c" {
			return a, nil
		}
		if a.phase == revealing || a.mode == modeDemo {
			a.summary = "No changes."
			return a, tea.Quit
		}
		// Wait for the worker so confirmed batches are accounted for.
		a.cancel()
		a.cancelling = true
	case "enter", "space", " ":
		if a.phase == revealing {
			return a.startReview()
		}
		if a.phase == scanning && a.mode == modeDemo {
			return a.finishScan(scanned{t: demoThread()}, true)
		}
	}
	return a, nil
}

func (a *application) animate(now time.Time) (tea.Model, tea.Cmd) {
	switch a.phase {
	case revealing, complete:
		age := now.Sub(a.burst)
		if age.Seconds() >= windup {
			a.radius, a.velocity = shock.Update(a.radius, a.velocity, 1)
		}
		if a.phase == revealing && age >= 1450*time.Millisecond {
			return a.startReview()
		}
		if a.phase == complete && age >= 1850*time.Millisecond {
			return a, tea.Quit
		}
	case scanning:
		if a.mode == modeDemo {
			elapsed := now.Sub(a.started)
			a.demo(elapsed)
			if elapsed >= 3950*time.Millisecond || a.still {
				_, cmd := a.finishScan(scanned{t: demoThread()}, false)
				if cmd != nil || a.phase == reviewing {
					return a, cmd
				}
			}
		}
	}
	return a, tick()
}

func (a *application) finale() (tea.Model, tea.Cmd) {
	a.phase = complete
	if a.still {
		return a, tea.Quit
	}
	a.burst = time.Now()
	a.radius, a.velocity = 0, 0
	return a, tick()
}
