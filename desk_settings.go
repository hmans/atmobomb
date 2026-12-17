package main

import (
	"context"
	"fmt"
	"os"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

func (m *desk) settings() {
	m.push(settings, nil, "Session only   enter change   esc back")
	m.refreshSettings()
}

func (m *desk) refreshSettings() {
	var rows []menuItem
	add := func(name, value string) { rows = append(rows, menuItem{name, value, ""}) }
	on := func(b bool) string {
		if b {
			return "On"
		}
		return "Off"
	}
	if !m.lockedDry {
		add("Block mode", m.o.mode())
	}
	if m.o.mode() == modeLive {
		if m.did != "" {
			add("Sign out", "@"+m.handle)
		} else {
			add(loginPage, "Browser OAuth")
		}
	} else if !m.o.demo {
		add("Your handle", m.handle)
	}
	if !m.o.demo && !m.o.cached {
		add("Refresh follows & blocks", "Sync now")
		if !m.lockedLocal && os.Getenv("OPENROUTER_API_KEY") != "" {
			add("OpenRouter", on(!m.o.local))
		}
	}
	if !m.lockedStill {
		add("Animation", on(!m.o.still))
	}
	add("Include low scores", on(m.o.all))
	add("Analyze images", on(m.p.Images.Enabled))
	add("Text model", m.p.Model)
	add("Image model", m.p.Images.Model)
	for i, b := range []float64{m.p.Budget.Run, m.p.Budget.Day, m.p.Budget.Month} {
		add([]string{"Run limit", "Daily limit", "Monthly limit"}[i], "$"+fmt.Sprint(b))
	}
	for i, r := range m.p.Rules {
		rows = append(rows, menuItem{r.Name, fmt.Sprint(r.Threshold), strconv.Itoa(i)})
	}
	m.page().rows = rows
}

func (m *desk) setting(row menuItem) tea.Cmd {
	if row.value != "" {
		i, _ := strconv.Atoi(row.value)
		m.editLimit(row.label+" · threshold (0–1)", &m.p.Rules[i].Threshold, true)
		return nil
	}
	switch row.label {
	case "Block mode":
		change := func() tea.Cmd { m.o.dryRun = !m.o.dryRun; m.identity(); m.home(); return nil }
		if m.o.dryRun {
			m.verify("Enable live blocking for this session?", change)
			return nil
		}
		m.o.account = m.handle
		return change()
	case loginPage:
		m.enterHandle(true)
	case "Your handle":
		m.enterHandle(false)
	case "Sign out":
		m.verify("Sign out @"+m.handle+" and remove the saved login?", func() tea.Cmd {
			return m.work("Signing out", func(ctx context.Context) (deskApply, error) {
				err := signOut(ctx)
				return func() { m.identity(); m.home() }, err
			})
		})
	case "Refresh follows & blocks":
		if !m.ready() {
			return nil
		}
		return m.work("Reading follows and blocks", func(ctx context.Context) (deskApply, error) {
			s, err := account(ctx, m.handle)
			if err != nil {
				return nil, err
			}
			if m.did != "" && s.did != m.did {
				return nil, fmt.Errorf("account mismatch")
			}
			db, err := openMirror()
			if err != nil {
				return nil, err
			}
			defer db.Close()
			g, err := s.snapshot(ctx, db, forceSync, nil)
			if err != nil {
				return nil, err
			}
			return func() { m.notice = fmt.Sprintf("Synced %d follows and %d blocks", len(g.following), len(g.blocked)) }, nil
		})
	case "Animation":
		m.o.still = !m.o.still
		m.refreshSettings()
		return m.nextFrame()
	case "OpenRouter":
		m.o.local = !m.o.local
	case "Include low scores":
		m.o.all = !m.o.all
	case "Analyze images":
		m.p.Images.Enabled = !m.p.Images.Enabled
	case "Text model", "Image model":
		m.ask(row.label, row.hint, func(s string) tea.Cmd {
			if s == "" {
				return nil
			}
			if row.label == "Text model" {
				m.p.Model = s
			} else {
				m.p.Images.Model = s
			}
			m.input = nil
			m.refreshSettings()
			return nil
		})
	case "Run limit":
		m.editLimit(row.label+" · USD", &m.p.Budget.Run, false)
	case "Daily limit":
		m.editLimit(row.label+" · USD", &m.p.Budget.Day, false)
	case "Monthly limit":
		m.editLimit(row.label+" · USD", &m.p.Budget.Month, false)
	}
	m.refreshSettings()
	return nil
}

func (m *desk) editLimit(label string, value *float64, threshold bool) {
	m.ask(label, fmt.Sprint(*value), func(s string) tea.Cmd {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || !(n >= 0 && n <= 100000) || threshold && !(n > 0 && n <= 1) {
			m.notice = "Invalid limit"
			return nil
		}
		*value = n
		m.input = nil
		m.refreshSettings()
		return nil
	})
}
