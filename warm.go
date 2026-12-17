package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type preview struct{ scanned }
type refreshed struct{ scanned }

func sourcePath(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "bsky.app" || !postPath.MatchString(u.Path) {
		return ""
	}
	return strings.TrimSuffix(u.Path, "/")
}

func (a *application) initialScan() tea.Msg {
	db, err := cache()
	if err != nil {
		return scanned{err: err}
	}
	result, ok := a.savedReview(db)
	db.Close()
	if !ok {
		return a.scan()
	}
	if a.cached {
		return result
	}
	return preview{result}
}

// A local preview has no PDS address, API key or network image loader.
func (a *application) savedReview(db *sql.DB) (scanned, bool) {
	ctx := a.ctx
	var did, uri string
	if db.QueryRowContext(ctx, "SELECT did,uri FROM review_sources WHERE owner=? AND path=?", a.owner, sourcePath(a.link)).Scan(&did, &uri) != nil {
		return scanned{}, false
	}
	if a.mode == modeLive && a.loginDID != did {
		return scanned{}, false
	}
	t, err := readSnapshot(ctx, db, uri)
	if err != nil || !t.Snapshot {
		return scanned{}, false
	}
	g, hit, err := loadGraph(ctx, a.db, did)
	if err != nil || !hit || g.protect(ctx, a.db, did) != nil {
		return scanned{}, false
	}
	loader, err := a.p.newImageLoader(ctx, db, a.db, nil)
	if err != nil {
		return scanned{}, false
	}
	loader.offline = true
	local := application{ctx: ctx, db: a.db, review: review{p: a.p, meter: &meter{limits: a.p.Budget}}}
	if a.cached {
		local.meter = a.meter
	}
	result := local.analyzeThread(sky{did: did}, g, t, loader)
	return result, result.err == nil
}

func (a *application) startPreview(result scanned) (tea.Model, tea.Cmd) {
	if a.cancelling {
		return a.finishScan(result)
	}
	// A snapshot can predate category discovery or a change in preferences.
	// Keep the scan animation and its live progress until scores are available.
	if a.needsAnalysis(result.t) {
		a.reopening = &result
		if !a.still {
			for _, r := range result.t.Replies {
				a.feed.text(r.Post.Record.Text, false)
			}
		}
		return a, func() tea.Msg { return a.scan() }
	}
	a.refreshStatus = "Checking for changes…"
	model, cmd := a.finishScan(result)
	if a.phase != reviewing {
		return model, cmd
	}
	// The UI replaces its review on each key press. Only share the synchronized
	// meter and database with the scan, never the interactive model.
	worker := &application{ctx: a.ctx, db: a.db, link: a.link, key: a.key, loginDID: a.loginDID, still: true,
		review: review{p: a.p, owner: a.owner, mode: a.mode, meter: a.meter}}
	worker.p.preferences = nil
	done := make(chan struct{})
	a.refreshDone = done
	var update refreshed
	go func() {
		defer close(done)
		update = refreshed{worker.scan()}
	}()
	return a, func() tea.Msg { <-done; return update }
}

func (a *application) needsAnalysis(t thread) bool {
	if a.key == "" || a.cached || len(t.Replies) == 0 || a.meter == nil {
		return false
	}
	b := a.p.Budget
	if b.Run == 0 || b.Day == 0 || b.Month == 0 || a.meter.read().Stop != "" {
		return false
	}
	if len(t.categories) == 0 && a.p.ThemeBudget == 0 {
		return false
	}
	for _, r := range t.Replies {
		if len(r.Scores) > 0 {
			return false
		}
	}
	return true
}

func (result scanned) refreshProblem(did, uri string) string {
	if result.err != nil || result.t.Snapshot || result.s.base == "" {
		return "Refresh failed · showing saved replies"
	}
	if result.s.did != did || result.t.Root.URI != uri {
		return "Account or thread changed · restart required"
	}
	return ""
}

func (a *application) acceptRefresh() tea.Cmd {
	result := a.refreshResult
	if result == nil || a.phase != reviewing {
		return nil
	}
	// Keep image references and confirmation indices stable until closed.
	if a.pictureView || a.showMemes || len(a.pending) > 0 || a.search.busy {
		a.refreshStatus = "Update ready · return to accounts"
		return nil
	}
	a.refreshResult = nil
	if problem := result.refreshProblem(a.accountDID, a.root.URI); problem != "" {
		a.refreshStatus = problem
		return nil
	}
	next := review{p: a.p, mode: a.mode, owner: a.owner, library: a.library, meter: a.meter,
		w: a.w, h: a.h, mono: a.mono, native: a.native, thumbnails: &thumbnailStrip{}}
	if err := next.loadScan(*result, a.includeAll); err != nil {
		a.refreshStatus = "Could not load updated review"
		return nil
	}
	old := a.review
	if old.filter != nil {
		a.returnToReport()
	}
	next.restoreChoices(a.review)
	next.restoreCursor(a.review)
	if a.stats != nil {
		next.openReport()
		if len(a.stats.rows) > 0 {
			row := a.stats.rows[a.reportPos]
			for i, r := range next.stats.rows {
				if r.section == row.section && r.key == row.key {
					next.reportPos = i
					if old.filter != nil {
						next.applyFilter(r)
						next.restoreCursor(old)
					}
					break
				}
			}
		}
	}
	next.help, next.helpOffset, next.costs = old.help, old.helpOffset, old.costs
	a.review, a.server = next, result.s
	return a.reviewPulse()
}

func (m *review) restoreChoices(old review) {
	m.manual = old.manual
	firstDiscovery := len(old.p.categories) == 0 && len(m.p.categories) > 0
	known, selected, safe, posts := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, c := range old.list {
		known[c.did] = true
		selected[c.did] = old.selected[i]
	}
	for _, list := range [][]candidate{old.list, old.hidden} {
		for _, c := range list {
			safe[c.did] = c.safe
			for _, e := range c.items {
				posts[e.Post.URI] = true
			}
		}
	}
	var replies, added int
	m.selected = map[int]bool{}
	// A report filter can promote a below-threshold account into the roster.
	hidden := m.hidden[:0]
	for _, c := range m.hidden {
		if selected[c.did] {
			m.list = append(m.list, c)
		} else {
			hidden = append(hidden, c)
		}
	}
	if len(hidden) != len(m.hidden) {
		m.hidden = hidden
		rankAccounts(m.list)
		m.indexMemes(m.memeStatus)
	}
	for _, list := range [][]candidate{m.list, m.hidden} {
		for i, c := range list {
			list[i].safe = safe[c.did]
			for _, e := range c.items {
				if !posts[e.Post.URI] {
					replies++
				}
			}
		}
	}
	for i, c := range m.list {
		if !known[c.did] {
			added++
		}
		firstMatch := firstDiscovery && known[c.did] && !m.manual[c.did] && c.score > 0
		if (selected[c.did] || firstMatch) && !c.safe {
			m.selected[i] = true
		}
	}
	if replies == 0 && added == 0 {
		m.flash("Up to date")
		return
	}
	m.flash(fmt.Sprintf("New replies %d · New candidates %d", replies, added))
}

func (m *review) restoreCursor(old review) {
	if len(old.list) == 0 || len(m.list) == 0 {
		return
	}
	m.pos = min(old.pos, len(m.list)-1)
	c := old.list[old.pos]
	for i, fresh := range m.list {
		if fresh.did != c.did {
			continue
		}
		m.pos = i
		for j, e := range fresh.items {
			if e.Post.URI == c.items[old.item].Post.URI {
				m.item, m.detail, m.scroll = j, old.detail, old.scroll
				break
			}
		}
		break
	}
}
