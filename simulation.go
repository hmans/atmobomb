package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type simulationTarget struct {
	DID, Handle, Reason, Skip string
}

type simulation struct {
	targets                         []simulationTarget
	ready, following, blocked, safe int
	cached                          bool
	checking                        bool
	cancel                          context.CancelFunc
	failure                         string
	id                              int64
	elapsed                         time.Duration
}

type checked struct {
	plan  *simulation
	graph graph
	err   error
}

// Snapshot the visible selection. Never pass the interactive review to a worker.
func (a *application) preflight() tea.Cmd {
	plan := &simulation{cached: a.cached}
	a.plan = plan
	for _, i := range a.pending {
		c := a.list[i]
		plan.targets = append(plan.targets, simulationTarget{DID: c.did, Handle: c.handle, Reason: c.reason})
	}
	if a.mode == modeDemo || a.db == nil {
		plan.ready = len(plan.targets)
		return nil
	}
	ctx, cancel := context.WithCancel(a.ctx)
	plan.cancel, plan.checking = cancel, true
	db, owner, s, cached := a.db, a.owner, a.server, a.cached
	return func() tea.Msg {
		defer cancel()
		g, err := checkProtection(ctx, db, s, owner, cached)
		return checked{plan, g, err}
	}
}

// Read public records only. A preview has a DID but no verified PDS yet.
func checkProtection(ctx context.Context, db *sql.DB, s sky, owner string, cached bool) (graph, error) {
	g, hit, err := loadGraph(ctx, db, s.did)
	if err != nil {
		return graph{}, err
	}
	if !hit {
		return graph{}, fmt.Errorf("missing account cache")
	}
	if !cached {
		if s.base == "" {
			resolved, err := account(ctx, owner)
			if err != nil {
				return graph{}, err
			}
			if resolved.did != s.did {
				return graph{}, fmt.Errorf("account changed")
			}
			s = resolved
		}
		head, err := s.latest(ctx)
		if err != nil {
			return graph{}, err
		}
		g.following, err = s.records(ctx, "follow", follows, nil)
		if err != nil {
			return graph{}, err
		}
		end, err := s.latest(ctx)
		if err != nil {
			return graph{}, err
		}
		if head != end {
			return graph{}, fmt.Errorf("account changed during check")
		}
	}
	err = g.protect(ctx, db, s.did)
	return g, err
}

func (p *simulation) classify(g graph) {
	skip := map[string]string{}
	for did := range g.protected {
		skip[did] = "Safe / self"
	}
	for _, did := range g.blocked {
		skip[did] = "Already blocked"
	}
	for _, did := range g.following {
		skip[did] = "Following"
	}
	for i, t := range p.targets {
		reason := skip[t.DID]
		if !strings.HasPrefix(t.DID, "did:") {
			reason = "Invalid identity"
		}
		p.targets[i].Skip = reason
		switch reason {
		case "":
			p.ready++
		case "Following":
			p.following++
		case "Already blocked":
			p.blocked++
		default:
			p.safe++
		}
	}
}

func (a *application) simulate() (tea.Model, tea.Cmd) {
	p := a.plan
	if p == nil || p.checking || p.failure != "" || p.ready == 0 {
		return a.backToReview()
	}
	p.elapsed = time.Since(a.countdownStart)
	a.summary = fmt.Sprintf("%d selected · no changes", p.ready)
	if a.mode == modeDry && a.db != nil {
		id, err := saveSimulation(a.db, a.accountDID, a.owner, a.root.URI, p)
		if err != nil {
			a.summary = "Could not save simulation · no blocks sent"
			a.flash(a.summary)
			return a.backToReview()
		}
		p.id = id
		a.summary = fmt.Sprintf("Dry run #%d · %d simulated · %d skipped · no blocks sent", id, p.ready, len(p.targets)-p.ready)
	}
	return a.finale()
}

func (a *application) backToReview() (tea.Model, tea.Cmd) {
	a.phase = reviewing
	a.pending = nil
	a.plan = nil
	a.burst = time.Time{}
	return a, tea.Batch(a.acceptRefresh(), a.reviewPulse())
}

func (a *application) resultKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "q":
		return a, tea.Quit
	case "r", "esc":
		for _, i := range a.pending {
			delete(a.selected, i)
		}
		return a.backToReview()
	case "u":
		if a.plan.id != 0 {
			if _, err := undoSimulation(a.db, a.owner, a.plan.id); err != nil {
				a.plan.failure = "Cannot undo this run"
				return a, nil
			}
		}
		a.summary = "Simulation undone · no blocks sent"
		a.flash("Simulation undone · selection restored")
		return a.backToReview()
	}
	return a, nil
}
