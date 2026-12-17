package main

import (
	"fmt"
	"sort"
	"strings"
)

type offense struct {
	id, title string
	order     int
}

type finding struct {
	offense
	label     string
	score     float64 // Only reply rules carry moderation scores.
	preferred bool
	frequency int
	image     int
}

func (f finding) suggested() bool { return f.preferred || f.score > 0 }

func (f finding) before(other finding) bool {
	if f.score != other.score {
		return f.score > other.score
	}
	if f.preferred != other.preferred {
		return f.preferred
	}
	if f.frequency != other.frequency {
		return f.frequency > other.frequency
	}
	return f.label != "" && other.label == ""
}

type evidence struct {
	reply
	reasons []finding
	ignored string
}

func (e evidence) primary() finding {
	if len(e.reasons) == 0 {
		return finding{}
	}
	return e.reasons[0]
}

func (e evidence) summary() string {
	var labels []string
	for _, f := range e.reasons {
		labels = append(labels, f.label)
	}
	if len(labels) == 0 && e.ignored != "" {
		return e.ignored
	}
	if len(labels) == 0 {
		return "No rule matched"
	}
	return strings.Join(labels, " / ")
}

type candidate struct {
	did, handle, reason string
	finding
	items []evidence
	extra int
}

func (p policy) memeRule(pic picture) memeRule {
	var rule memeRule
	if pic.Group == "" {
		return rule
	}
	for _, r := range p.Memes {
		if pic.Group == "name:"+templateKey(r.Name) {
			rule = r
			break
		}
	}
	if action := p.preferences[pic.Group]; action != "" {
		rule.Action = action
	}
	return rule
}

func (p policy) evaluate(r reply, counts map[string]int) evidence {
	e := evidence{reply: r}
	for i, rule := range p.Rules {
		if v := r.Scores[rule.ID]; v >= rule.Threshold {
			title := strings.TrimSpace(rule.Name)
			label := fmt.Sprintf("%s %.0f%%", title, 100*v)
			e.reasons = append(e.reasons, finding{offense: offense{"rule:" + rule.ID, title, i}, label: label, score: v})
		}
	}
	for i, pic := range r.Pictures {
		rule := p.memeRule(pic)
		if rule.Action == "ignore" {
			if e.ignored == "" {
				e.ignored = "Ignored · " + p.imageLabel(pic)
			}
			continue
		}
		label := p.imageLabel(pic)
		if pic.Known {
			label = "Known meme · " + label
		}
		group := offense{"images", "Images to review", len(p.Rules) + 2}
		if pic.Group != "" && (rule.Action == "suggest" || pic.Meme.Name != "" || counts[pic.Group] > 1) {
			title := pic.Meme.title()
			if title == "" {
				title = "Similar images"
			}
			group = offense{"image:" + pic.Group, title, len(p.Rules) + 1}
			if rule.Action == "suggest" {
				group.order = len(p.Rules)
			}
		}
		e.reasons = append(e.reasons, finding{offense: group, label: label, preferred: rule.Action == "suggest", frequency: counts[pic.Group], image: i})
	}
	if r.Manual != "" && (len(r.Pictures) == 0 || len(e.reasons) > 0 || strings.TrimSpace(r.Post.Record.Text) != "") {
		e.reasons = append(e.reasons, finding{label: r.Manual})
	} else if len(r.Pictures) == 0 {
		if r.Media {
			e.reasons = append(e.reasons, finding{label: "Media · no preview"})
		} else if strings.TrimSpace(r.Post.Record.Text) == "" {
			e.reasons = append(e.reasons, finding{label: "No text · inspect manually"})
		}
	}
	sort.SliceStable(e.reasons, func(i, j int) bool { return e.reasons[i].before(e.reasons[j]) })
	return e
}

func (c *candidate) summarize() {
	c.finding = finding{}
	n := 0
	for _, e := range c.items {
		if f := e.primary(); f.before(c.finding) {
			c.finding = f
		}
		n += len(e.reasons)
	}
	c.reason = c.label
	c.extra = max(0, n-1)
	if c.reason == "" {
		c.reason = "No match"
		for _, e := range c.items {
			if e.ignored != "" {
				c.reason = e.ignored
				break
			}
		}
	}
}

func (p policy) candidates(t thread, all bool) []candidate {
	counts := map[string]int{}
	for _, r := range t.Replies {
		for _, pic := range r.Pictures {
			if pic.Group != "" {
				counts[pic.Group]++
			}
		}
	}
	byID := map[string]*candidate{}
	var accounts []*candidate
	for _, r := range t.Replies {
		a := r.Post.Author
		c := byID[a.DID]
		if c == nil {
			c = &candidate{did: a.DID, handle: a.Handle}
			byID[a.DID] = c
			accounts = append(accounts, c)
		}
		c.items = append(c.items, p.evaluate(r, counts))
	}
	var list []candidate
	for _, c := range accounts {
		sort.SliceStable(c.items, func(i, j int) bool { return c.items[i].primary().before(c.items[j].primary()) })
		c.summarize()
		if c.label != "" || all {
			list = append(list, *c)
		}
	}
	p.groupAccounts(list)
	return list
}

// Within an offense, preserve the order in which the thread was read.
func (p policy) groupAccounts(list []candidate) {
	first := map[string]int{}
	for i := range list {
		c := &list[i]
		if c.id == "" {
			c.offense = offense{"manual", "Manual review", len(p.Rules) + 3}
			if c.label == "" {
				c.offense = offense{"other", "No match", len(p.Rules) + 4}
			}
		}
		if _, seen := first[c.id]; !seen {
			first[c.id] = i
		}

	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.order != b.order {
			return a.order < b.order
		}
		return first[a.id] < first[b.id]
	})
}
