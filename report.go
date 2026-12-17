package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	themeSection    = "Recurring themes"
	categorySection = "Categories"
	imageSection    = "Memes & images"
	repeatedSection = "Repeated replies"
)

type reportHit struct{ account, item int }
type reportRow struct {
	section, label, key string
	hits                []reportHit
	preview             []picture
}
type threadReport struct {
	notice                 string
	accounts               []candidate
	rows                   []reportRow
	replies, scored, dated int
	first, last            time.Time
	activity               [32]int
}

// Include replies below the review threshold. Never include the saved meme catalog.
func buildReport(p policy, accounts []candidate) *threadReport {
	r := &threadReport{accounts: accounts}
	groups := map[string]*reportRow{}
	var dates []time.Time
	for i, c := range accounts {
		for j, e := range c.items {
			r.replies++
			if e.scored {
				r.scored++
			}
			if at, err := time.Parse(time.RFC3339, e.Post.Record.CreatedAt); err == nil {
				dates = append(dates, at)
				if r.first.IsZero() || at.Before(r.first) {
					r.first = at
				}
				if at.After(r.last) {
					r.last = at
				}
			}
			add := func(section, key, label string, preview []picture) {
				id := section + "/" + key
				row := groups[id]
				if row == nil {
					row = &reportRow{section: section, key: key, label: clean(label), preview: preview}
					groups[id] = row
				}
				// Evidence is ranked. Keep the first matching reply per account.
				if n := len(row.hits); n == 0 || row.hits[n-1].account != i {
					row.hits = append(row.hits, reportHit{i, j})
				}
			}
			if e.Theme != nil {
				add(themeSection, e.Theme.id, e.Theme.name, nil)
			}
			for _, cat := range p.categories {
				if v, ok := e.Scores[cat.ID]; ok && v >= cat.Threshold {
					add(categorySection, cat.ID, cat.Name, nil)
				}
			}
			for k, pic := range e.Pictures {
				if pic.Group != "" {
					label := pic.Meme.title()
					if label == "" {
						label = p.imageLabel(pic)
					}
					add(imageSection, pic.Group, label, e.Pictures[k:k+1])
				}
			}
			text := strings.Join(strings.Fields(clean(e.Post.Record.Text)), " ")
			key := strings.TrimRightFunc(strings.ToLower(text), unicode.IsPunct)
			if len([]rune(key)) >= 8 {
				add(repeatedSection, key, "“"+text+"”", nil)
			}
		}
	}
	r.dated = len(dates)
	for _, at := range dates {
		bucket := 0
		if span := r.last.Sub(r.first); span > 0 {
			bucket = min(len(r.activity)-1, int(float64(at.Sub(r.first))/float64(span)*float64(len(r.activity))))
		}
		r.activity[bucket]++
	}
	for _, section := range []string{categorySection, themeSection, imageSection, repeatedSection} {
		var rows []reportRow
		for _, row := range groups {
			if row.section != section || section == repeatedSection && len(row.hits) < 2 {
				continue
			}
			// A local theme may lead to exactly the same replies as a category.
			if section == themeSection && slices.ContainsFunc(r.rows, func(other reportRow) bool {
				return other.section == categorySection && slices.Equal(row.hits, other.hits)
			}) {
				continue
			}
			rows = append(rows, *row)
		}
		sort.SliceStable(rows, func(i, j int) bool {
			a, b := rows[i], rows[j]
			if len(a.hits) != len(b.hits) {
				return len(a.hits) > len(b.hits)
			}
			if a.label != b.label {
				return a.label < b.label
			}
			return a.hits[0].account < b.hits[0].account
		})
		if section != categorySection {
			rows = rows[:min(5, len(rows))]
		}
		r.rows = append(r.rows, rows...)
	}
	return r
}

func (m *review) openReport() {
	accounts := append([]candidate(nil), m.list...)
	accounts = append(accounts, m.hidden...)
	rankAccounts(accounts)
	m.stats = buildReport(m.p, accounts)
	m.reportPos = min(m.reportPos, max(0, len(m.stats.rows)-1))
	m.showMemes = false
	m.detail = false
	m.feedback = ""
}

func (m *review) reportKey(key string) {
	switch key {
	case "+", "-", "0":
		m.rateCategory(key)
	case "tab", "esc":
		m.stats = nil
	case "up", "k":
		m.reportPos = max(0, m.reportPos-1)
	case "down", "j":
		m.reportPos = max(0, min(len(m.stats.rows)-1, m.reportPos+1))
	case "enter":
		if len(m.stats.rows) > 0 {
			m.applyFilter(m.stats.rows[m.reportPos])
		}
	}
}

// Filtered indices refer only to visible accounts, including for Ctrl+B.
// Keep the original selection intact until we merge changes by DID.
type reportFilter struct {
	report   *threadReport
	row      reportRow
	list     []candidate
	selected map[int]bool

	pos, item int
}

func (m *review) applyFilter(row reportRow) {
	f := &reportFilter{report: m.stats, row: row, list: m.list, selected: m.selected, pos: m.pos, item: m.item}
	picked := map[string]bool{}
	for i, on := range m.selected {
		picked[m.list[i].did] = on
	}
	m.list = nil
	m.selected = map[int]bool{}
	for i, hit := range row.hits {
		c := m.stats.accounts[hit.account]
		m.list = append(m.list, c)

		if picked[c.did] && !c.safe {
			m.selected[i] = true
		}
	}
	m.filter = f
	m.pos, m.item, m.scroll = 0, row.hits[0].item, 0
	m.stats = nil
}

func (m *review) returnToReport() {
	f := m.filter
	// Restore the exact row order even when a hidden account joined the list.
	m.stats = f.report
	filtered, picked := m.list, m.selected
	m.list, m.selected, m.pos, m.item = f.list, f.selected, f.pos, f.item
	if m.selected == nil {
		m.selected = map[int]bool{}
	}
	m.filter = nil
	m.detail = false
	m.scroll = 0
	m.feedback = ""
	byID := map[string]int{}
	for i, c := range m.list {
		byID[c.did] = i
	}
	added := false
	for i, c := range filtered {
		idx, ok := byID[c.did]
		if !ok {
			if !picked[i] && !c.safe {
				continue
			}
			idx = len(m.list)
			m.list = append(m.list, c)
			byID[c.did] = idx
			added = true
		}
		m.list[idx].safe = c.safe
		m.stats.accounts[f.row.hits[i].account].safe = c.safe
		if picked[i] && !c.safe {
			m.selected[idx] = true
		} else {
			delete(m.selected, idx)
		}
	}
	if added {
		keep := m.hidden[:0]
		for _, c := range m.hidden {
			if _, ok := byID[c.did]; !ok {
				keep = append(keep, c)
			}
		}
		m.hidden = keep
		m.indexMemes(m.memeStatus)
		m.groupPos, m.member = 0, 0
		m.regroup()
	}
}

func (r *threadReport) timeline() string {

	peak := 0
	for _, n := range r.activity {
		peak = max(peak, n)
	}
	var bars strings.Builder
	for _, n := range r.activity {
		if n == 0 {
			bars.WriteString(muted.Render("·"))
			continue
		}
		glyph := string([]rune("▁▂▃▄▅▆▇█")[(8*n-1)/peak])
		if n == peak {
			bars.WriteString(accent.Render(glyph))
		} else {
			bars.WriteString(mint.Render(glyph))
		}
	}
	return fmt.Sprintf("%s  %s  %s", r.first.Local().Format("02 Jan 15:04"), bars.String(), r.last.Local().Format("02 Jan 15:04"))
}
