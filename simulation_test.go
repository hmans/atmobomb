package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func dryFixture(t *testing.T) *application {
	t.Helper()
	db := testDB(t)
	g := graph{head: "old", following: []string{}, blocked: []string{"did:blocked"}}
	if err := g.save(t.Context(), db, "did:me"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO safe_accounts VALUES('did:me','did:safe','safe')"); err != nil {
		t.Fatal(err)
	}
	a := &application{ctx: t.Context(), db: db, still: true, all: true, review: review{mode: modeDry, owner: "@me", w: 80, h: 24, library: db}}
	a.finishScan(scanned{s: sky{"https://test/", "did:me"}, t: warmThread("safe", "friend", "blocked", "other")})
	for i := range a.list {
		a.toggle(i)
	}
	return a
}

func TestDryRunPreflightAndHistory(t *testing.T) {
	a := dryFixture(t)
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected authenticated request")
		}
		switch r.URL.Path {
		case "/com.atproto.sync.getLatestCommit":
			return response(200, `{"cid":"new"}`)
		case "/com.atproto.repo.listRecords":
			if r.URL.Query().Get("collection") != "app.bsky.graph.follow" {
				t.Fatal("downloaded blocks")
			}
			return response(200, `{"records":[{"value":{"$type":"app.bsky.graph.follow","subject":"did:friend"}}]}`)
		}
		t.Fatal(r.URL)
		return nil
	})
	_, check := a.Update(ctrlB())
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	a.Update(enter)
	if a.phase != reviewing || !a.plan.checking {
		t.Fatal("countdown before checks")
	}
	a.Update(check())
	p := a.plan
	if calls != 3 || p.ready != 1 || p.safe != 1 || p.blocked != 1 || p.following != 1 {
		t.Fatal(calls, p)
	}
	t.Log("\n" + ansi.Strip(a.View().Content))
	a.Update(enter)
	for range 3 {
		a.Update(countdownTick{a.countdownStart})
	}
	if a.phase != complete || p.id == 0 || !strings.Contains(a.View().Content, "Simulation complete") {
		t.Fatal(a.View().Content)
	}
	var buf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	if err := printHistory(cmd, a.db, a.owner, p.id); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"DRY RUN", "1 simulated · 3 skipped", "did:other", "No match", "Already blocked", "Following", "Safe / self"} {
		if !strings.Contains(buf.String(), s) {
			t.Fatal(s, buf.String())
		}
	}
	if _, err := undoSimulation(a.db, "@stranger", p.id); err == nil {
		t.Fatal("cross-account undo")
	}
	a.Update(tea.KeyPressMsg{Code: 'u'})
	if a.phase != reviewing || len(a.selected) != 4 {
		t.Fatal("selection lost")
	}
	buf.Reset()
	if err := printHistory(cmd, a.db, a.owner, 0); err != nil || !strings.Contains(buf.String(), "UNDONE") {
		t.Fatal(err, buf.String())
	}
	if _, err := undoSimulation(a.db, a.owner, 0); err == nil {
		t.Fatal("undid twice")
	}
	var count int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM block_history").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	g, _, err := loadGraph(a.ctx, a.db, "did:me")
	if err != nil || len(g.blocked) != 1 || g.head != "old" {
		t.Fatal("modified mirror")
	}
}

func TestDryRunCancellationAndReturn(t *testing.T) {
	a := dryFixture(t)
	a.cached = true
	mock(t, func(r *http.Request) *http.Response { t.Fatal("cached run used network"); return nil })
	_, first := a.Update(ctrlB())
	stale := first()
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	_, second := a.Update(ctrlB())
	a.Update(stale)
	if !a.plan.checking {
		t.Fatal("accepted old check")
	}
	a.Update(second())
	if a.plan.ready != 2 {
		t.Fatal(a.plan)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	var n int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM simulations").Scan(&n); err != nil || n != 0 {
		t.Fatal("cancelled run saved")
	}
	_, check := a.Update(ctrlB())
	a.Update(check())
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a.still = false
	for range 3 {
		a.Update(countdownTick{a.countdownStart})
	}
	a.Update(frame(a.burst.Add(2 * time.Second)))
	if !strings.Contains(a.View().Content, "r return") {
		t.Fatal("missing result")
	}
	a.Update(tea.KeyPressMsg{Code: 'r'})
	if a.phase != reviewing || len(a.selected) != 0 || a.plan != nil || len(a.pending) > 0 {
		t.Fatal("did not return")
	}
	if _, err := undoSimulation(a.db, a.owner, 0); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunRejectsFailedOrEmptyCheck(t *testing.T) {
	a := dryFixture(t)
	for _, fail := range []bool{false, true} {
		_, check := a.Update(ctrlB())
		mock(t, func(r *http.Request) *http.Response {
			if fail {
				return response(400, "{}")
			}
			if strings.HasSuffix(r.URL.Path, "getLatestCommit") {
				return response(200, `{"cid":"new"}`)
			}
			return response(200, `{"records":[{"value":{"$type":"app.bsky.graph.follow","subject":"did:friend"}},{"value":{"$type":"app.bsky.graph.follow","subject":"did:other"}}]}`)
		})
		a.Update(check())
		a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if a.phase != reviewing || a.plan.ready != 0 || (a.plan.failure != "") != fail {
			t.Fatal(a.plan)
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	}
}

func TestSimulationSizes(t *testing.T) {
	a := dryFixture(t)
	a.cached = true
	_, check := a.Update(ctrlB())
	a.Update(check())
	for _, size := range [][2]int{{32, 10}, {44, 13}, {60, 15}, {70, 18}, {100, 30}} {
		a.w, a.h = size[0], size[1]
		for _, done := range []bool{false, true} {
			text := ansi.Strip(a.screen(a.simulationPanel(done)).Content)
			want := "Esc back"
			if done {
				want = "q quit"
			}
			if !strings.Contains(text, want) || strings.Count(text, "\n") >= a.h {
				t.Fatal(text)
			}
			for _, line := range strings.Split(text, "\n") {
				if ansi.StringWidth(line) > a.w {
					t.Fatal(line)
				}
			}
		}
	}
	a.w, a.h = 5, 4
	a.screen(a.simulationPanel(true))
}
