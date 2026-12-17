package main

import (
	"context"
	"database/sql"
	"fmt"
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
	runID int64
	n     int
	err   error
}

type pulse struct{}

func heartbeat() tea.Cmd {
	return tea.Tick(time.Second/15, func(time.Time) tea.Msg { return pulse{} })
}

type frame time.Time

func tick() tea.Cmd { return tea.Tick(time.Second/30, func(t time.Time) tea.Msg { return frame(t) }) }

type phase uint8

const (
	scanning phase = iota
	reviewing
	countdown
	writing
	complete
)

const (
	modeLive = "LIVE"
	modeDemo = "DEMO"
	modeDry  = "DRY RUN"
)

type application struct {
	quit          bool
	reopening     *scanned
	refreshResult *scanned
	refreshDone   chan struct{}
	pulsePending  bool
	graphics      graphics
	cached        bool
	review
	phase               phase
	ctx                 context.Context
	cancel              context.CancelFunc
	db                  *sql.DB
	server              sky
	link, key, loginDID string
	still, cancelling   bool
	started, burst      time.Time
	countdownStart      time.Time
	remaining           int
	radius, velocity    float64
	progress            tracker
	feed                scanFeed
	demoFeed            sync.Once
	summary             string
	err                 error
}

func (a *application) Init() tea.Cmd {
	cmds := []tea.Cmd{tick()}
	if a.mode != modeDemo {
		cmds = append(cmds, a.initialScan)
	}
	if a.graphics.probe {
		cmds = append(cmds, graphicsQuery())
	}
	return tea.Batch(cmds...)
}

func (a *application) scan() scanned {
	ctx := a.ctx
	log := a.progress.record
	s, err := account(ctx, a.owner)
	if err != nil {
		return scanned{err: err}
	}
	if a.mode == modeLive && s.did != a.loginDID {
		return scanned{err: fmt.Errorf("account mismatch. Open atmobomb and sign in for %s", clean(a.owner))}
	}
	log(connect, 0, 0, "Connected")
	g, err := s.snapshot(ctx, a.db, forReview, log)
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
	var feed *scanFeed
	if !a.still {
		feed = &a.feed
	}
	loader, err := a.p.newImageLoader(ctx, db, a.db, feed)
	if err != nil {
		return scanned{err: err}
	}
	t, err := loadThread(ctx, db, uri, log, a.cached)
	if err != nil {
		return scanned{err: err}
	}
	if _, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO review_sources VALUES(?,?,?,?)", a.owner, sourcePath(a.link), s.did, uri); err != nil {
		return scanned{err: err}
	}
	return a.analyzeThread(s, g, t, loader)
}

func (a *application) analyzeThread(s sky, g graph, t thread, loader *imageLoader) scanned {
	ctx, db, log := a.ctx, loader.db, a.progress.record
	replies := t.unprotectedReplies(g.protected)
	detail := fmt.Sprintf("%d found · %d excluded", len(t.Replies), len(t.Replies)-len(replies))
	if t.Cached > 0 && t.Cached < len(t.Replies) {
		detail = fmt.Sprintf("%d unchanged · %d new/edited", t.Cached, len(t.Replies)-t.Cached)
	}
	if t.Snapshot || t.Cached == len(t.Replies) && t.Cached > 0 {
		detail = fmt.Sprintf("%d cached · %d excluded", t.Cached, len(t.Replies)-len(replies))
	}
	t.Excluded = len(t.Replies) - len(replies)
	t.Replies = replies
	t.feed = loader.feed
	for _, r := range replies {
		t.feed.text(r.Post.Record.Text, false)
	}
	if err := loader.finish(ctx, &t, log); err != nil {
		return scanned{err: err}
	}
	log(fetch, 0, 0, detail)
	groups := a.p.Images.prepareGroups(ctx, a.db, &t)
	a.p.Images.organize(ctx, a.db, a.meter, a.key, &t, groups, log)
	start := a.meter.read().Run
	a.p.findThemes(ctx, db, a.meter, &t, a.key, log)
	log(analyze, 0, 0, "Discovering categories")
	a.p.discover(ctx, a.db, a.meter, &t, s.did, a.key, int64(a.p.ThemeBudget*dollar)-(a.meter.read().Run-start))
	analysisPolicy := a.p
	analysisPolicy.categories = t.categories
	log(analyze, 0, len(replies), fmt.Sprintf("0 / %d replies", len(replies)))
	err := analysisPolicy.analyze(ctx, db, a.meter, &t, a.key, log)
	if err == nil {
		if a.p.Images.Enabled && a.p.Images.Similarity.Enabled && ctx.Err() == nil {
			t.visual = &visualIndex{ctx: ctx, db: a.db, meter: a.meter, key: a.key, remaining: int64(a.p.Images.VectorBudget * dollar)}
			status := t.visual.index(groups, log)
			if status != "" {
				if t.MemeStatus != "" {
					t.MemeStatus += " · "
				}
				t.MemeStatus += status
			}
			t.visual.linkThemes(&t, groups)
		}
		err = ctx.Err()
	}
	return scanned{s, t, err}
}

func (t *thread) unprotectedReplies(protected map[string]bool) []reply {
	protected[t.Root.Author.DID] = true
	excluded := map[string]bool{}
	replies := t.Replies[:0]
	for _, r := range t.Replies {
		if !protected[r.Post.Author.DID] {
			replies = append(replies, r)
		} else {
			excluded[r.Post.Author.DID] = true
		}
	}
	t.excludedAccounts = len(excluded)
	return replies
}

func (a *application) finishScan(result scanned) (tea.Model, tea.Cmd) {
	if a.cancelling {
		a.summary = "Scan cancelled. No changes."
		return a, tea.Quit
	}
	if result.err != nil {
		a.err = result.err
		return a, tea.Quit
	}
	a.server = result.s
	if err := a.review.loadScan(result, true); err != nil {
		a.err = err
		return a, tea.Quit
	}
	if a.refreshStatus == "" && len(a.list) == 0 && len(a.memes) == 0 && len(a.hidden) == 0 {
		a.summary = fmt.Sprintf("No candidates. %d thread gaps.", a.gaps)
		return a, tea.Quit
	}
	return a.startReview()
}

func (a *review) loadScan(result scanned, all bool) error {
	a.root = result.t.Root
	a.discoveryStatus = result.t.discoveryStatus
	if result.t.categories != nil {
		a.p.categories = result.t.categories
	}
	if err := a.loadRatings(result.s.did); err != nil {
		return err
	}
	a.themeStatus = result.t.ThemeStatus
	a.visual = result.t.visual
	a.gaps = result.t.Gaps
	a.excluded = result.t.Excluded
	a.excludedAccounts = result.t.excludedAccounts
	a.includeAll = all
	if result.t.Snapshot {
		a.savedAt = time.Unix(result.t.Synced, 0).Format("02 Jan 15:04")
	}
	a.accountDID = result.s.did
	if a.library != nil {
		prefs, err := loadPreferences(a.library, a.accountDID)
		if err != nil {
			return err
		}
		a.p.preferences = prefs
	}
	for _, c := range a.p.candidates(result.t, true) {
		if all || c.label != "" {
			a.list = append(a.list, c)
		} else {
			a.hidden = append(a.hidden, c)
		}
	}
	if err := a.loadCatalog(); err != nil {
		return err
	}
	if a.visual != nil {
		for _, e := range a.visual.entries {
			a.catalog = append(a.catalog, picture{Group: e.group, Meme: memeLabel{Description: e.title}})
		}
	}
	a.scoreImages()
	rankAccounts(a.list)
	a.indexMemes(result.t.MemeStatus)
	return nil
}

func (a *application) demo(elapsed time.Duration) {
	for i, d := range []string{"Connected", "12 cached", "3 cached", "8 found · 0 excluded"} {
		if elapsed >= time.Duration(i+1)*550*time.Millisecond {
			a.progress.record(i, 0, 0, d)
			a.progress.record(i+1, 0, 0, "")
		}
	}
	if !a.still && elapsed >= 1650*time.Millisecond {
		a.demoFeed.Do(func() {
			for _, r := range demoReportThread().Replies {
				a.feed.text(r.Post.Record.Text, false)
				for _, pic := range r.Pictures {
					a.feed.text(pic.Meme.Name, true)
				}
			}
		})
	}
	if elapsed >= 2200*time.Millisecond {
		n := min(8, int((elapsed-2200*time.Millisecond)/(200*time.Millisecond)))
		a.progress.record(analyze, n, 8, fmt.Sprintf("%d / 8 replies", n))
	}
}

var shock = harmonica.NewSpring(harmonica.FPS(30), 12, 0.51)

func (a *application) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if k.String() == "ctrl+c" && a.phase != writing {
			msg = tea.KeyPressMsg{Code: tea.KeyEsc}
		}
		a.quit = k.String() == "q" && !(a.phase == reviewing && (a.search.typing || a.search.busy))
	}
	if profile, ok := msg.(tea.ColorProfileMsg); ok {
		a.mono = profile.Profile <= colorprofile.ASCII
	}
	if _, ok := msg.(pulse); ok {
		a.pulsePending = false
		if a.phase != reviewing && a.phase != countdown {
			return a, nil
		}
		a.beat++
		return a, a.reviewPulse()
	}
	if v, ok := msg.(checked); ok {
		if a.phase == reviewing && a.plan == v.plan && a.plan.checking {
			a.plan.checking = false
			if v.err != nil {
				a.plan.failure = "Protection check failed"
			} else {
				a.plan.classify(v.graph)
			}
		}
		return a, nil
	}
	if v, ok := msg.(refreshed); ok {
		a.refreshResult = &v.scanned
		return a, a.acceptRefresh()
	}
	if a.phase == countdown {
		return a.updateCountdown(msg)
	}
	if a.phase == reviewing {
		return a.updateReview(msg)
	}
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = v.Width, v.Height
	case preview:
		return a.startPreview(v.scanned)
	case scanned:
		if a.phase == scanning {
			if saved := a.reopening; saved != nil {
				a.reopening = nil
				if problem := v.refreshProblem(saved.s.did, saved.t.Root.URI); problem != "" {
					a.refreshStatus = problem
					v = *saved
				}
			}
			return a.finishScan(v)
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
	return a, nil
}

// The lists are static. Only animate the confirmation and countdown,
// or refresh while a temporary status message is visible.
func (a *application) reviewPulse() tea.Cmd {
	if a.pulsePending || a.still {
		return nil
	}
	if len(a.pending) == 0 && (a.feedback == "" || !time.Now().Before(a.until)) {
		return nil
	}
	a.pulsePending = true
	return heartbeat()
}

func (a *application) updateReview(msg tea.Msg) (tea.Model, tea.Cmd) {
	opening := len(a.pending) == 0
	next, cmd := a.review.Update(msg)
	a.review = next.(review)
	if opening && len(a.pending) > 0 && a.mode != modeLive {
		cmd = tea.Batch(cmd, a.preflight())
	} else if len(a.pending) == 0 && a.plan != nil {
		if a.plan.cancel != nil {
			a.plan.cancel()
		}
		a.plan = nil
	}
	if !a.approved {
		return a, tea.Batch(cmd, a.acceptRefresh(), a.reviewPulse())
	}
	a.approved = false
	a.phase = countdown
	a.countdownStart = time.Now()
	a.remaining = 3
	return a, countSecond(a.countdownStart)
}

type countdownTick struct{ start time.Time }

func countSecond(start time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return countdownTick{start} })
}

func (a *application) updateCountdown(msg tea.Msg) (tea.Model, tea.Cmd) {
	var exit tea.Cmd
	switch v := msg.(type) {
	case tea.KeyPressMsg:
		switch v.String() {
		case "q":
			exit = tea.Quit
		case "esc":
		default:
			return a, nil
		}
	case tea.WindowSizeMsg:
		a.w, a.h = v.Width, v.Height
		if !a.tooSmall() {
			return a, nil
		}
	case countdownTick:
		if v.start != a.countdownStart {
			return a, nil
		}
		a.remaining--
		if a.remaining > 0 {
			return a, countSecond(a.countdownStart)
		}
		return a.applySelection()
	default:
		return a, nil
	}
	a.flash("Countdown cancelled")
	_, cmd := a.backToReview()
	return a, tea.Batch(exit, cmd)
}

func (a *application) applySelection() (tea.Model, tea.Cmd) {
	if a.mode != modeLive {
		return a.simulate()
	}
	ids := a.ids()
	run := &blockRun{thread: a.root.URI, reasons: map[string]string{}}
	for _, i := range a.pending {
		c := a.list[i]
		run.reasons[c.did] = c.reason
	}
	a.phase = writing
	a.started = time.Now()
	a.progress.record(connect, 0, 0, "Checking OAuth session")
	return a, tea.Batch(tick(), func() tea.Msg {
		l, err := currentLogin()
		if err != nil {
			return written{err: err}
		}
		n, err := a.server.block(a.ctx, a.db, l, ids, a.progress.record, run)
		return written{n: n, err: err, runID: run.id}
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
	if v.runID > 0 {
		a.summary += fmt.Sprintf(" · Block history #%d", v.runID)
	}
	return a.finale()
}

func (a *application) processKey(key string) (tea.Model, tea.Cmd) {
	if a.phase == complete {
		if a.plan != nil && a.mode != modeLive {
			if !a.burst.IsZero() && key != "q" && key != "ctrl+c" && key != "r" && key != "u" {
				a.burst = time.Time{}
				return a, nil
			}
			return a.resultKey(key)
		}
		return a, tea.Quit
	}
	switch key {
	case "ctrl+c", "q", "esc":
		if a.phase == writing && key != "ctrl+c" {
			return a, nil
		}
		if a.mode == modeDemo {
			a.summary = "No changes."
			return a, tea.Quit
		}
		// Wait for the worker so confirmed batches are accounted for.
		a.cancel()
		a.cancelling = true
	case "enter", "space", " ":
		if a.phase == scanning && a.mode == modeDemo {
			return a.finishScan(scanned{t: demoReportThread()})
		}
	}
	return a, nil
}

func (a *application) animate(now time.Time) (tea.Model, tea.Cmd) {
	switch a.phase {
	case complete:
		age := now.Sub(a.burst)
		if a.burst.IsZero() {
			return a, nil
		}
		a.radius, a.velocity = shock.Update(a.radius, a.velocity, 1)
		if age >= 1850*time.Millisecond {
			if a.plan != nil && a.mode != modeLive {
				a.burst = time.Time{}
				return a, nil
			}
			return a, tea.Quit
		}
	case writing: // Keep the protection and write progress moving.
	case scanning:
		if a.mode == modeDemo {
			elapsed := now.Sub(a.started)
			a.demo(elapsed)
			if elapsed >= 3950*time.Millisecond || a.still {
				return a.finishScan(scanned{t: demoReportThread()})
			}
		}
	default:
		return a, nil
	}
	return a, tick()
}

func (a *application) finale() (tea.Model, tea.Cmd) {
	a.phase = complete
	if a.still {
		if a.plan != nil && a.mode != modeLive {
			return a, nil
		}
		return a, tea.Quit
	}
	a.burst = time.Now()
	a.radius, a.velocity = 0, 0
	// The live write already has a frame timer in flight.
	if a.mode == modeLive {
		return a, nil
	}
	return a, tick()
}
