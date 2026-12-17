package main

import (
	"fmt"
	"sort"
	"strings"
)

type finding struct {
	label     string
	score     float64 // Confidence of a BAD category match.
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
	peak    float64
	scored  bool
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
		return "No category matched"
	}
	return strings.Join(labels, " / ")
}

type candidate struct {
	did, handle, reason string
	finding
	items                        []evidence
	extra                        int
	peak                         float64
	scored, safe, hasHiddenReply bool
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
	for _, cat := range p.categories {
		v, ok := r.Scores[cat.ID]
		if !ok {
			continue
		}
		if cat.Rating == "bad" {
			e.peak = max(e.peak, v)
		}
		e.scored = true
		if v >= cat.Threshold {
			title := strings.TrimSpace(cat.Name)
			label := fmt.Sprintf("%s %.0f%%", title, 100*v)
			f := finding{label: label}
			if cat.Rating == "bad" {
				f.score = v
			} else if cat.Rating == "good" {
				f.label = "GOOD · " + label
			}
			e.reasons = append(e.reasons, f)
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
		e.reasons = append(e.reasons, finding{label: label, preferred: rule.Action == "suggest", frequency: counts[pic.Group], image: i})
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
	if r.HiddenByAuthor && len(e.reasons) == 0 {
		e.reasons = append(e.reasons, finding{label: hiddenReplyReason})
	}
	sort.SliceStable(e.reasons, func(i, j int) bool { return e.reasons[i].before(e.reasons[j]) })
	return e
}

// A moderation signal for review only. Never change model scores or preselection.
const hiddenReplyFloor = 0.50
const hiddenReplyReason = "Hidden by thread author"

// Combine display scores without changing category matches or preselection.
func (c *candidate) updatePeak() {
	c.peak, c.scored, c.hasHiddenReply = 0, false, false
	for _, e := range c.items {
		if e.HiddenByAuthor {
			c.hasHiddenReply = true
			c.peak = max(c.peak, hiddenReplyFloor)
			c.scored = true
		}
		c.peak = max(c.peak, e.peak)
		c.scored = c.scored || e.scored
		if b := strongestBad(e.Pictures, nil); b != nil {
			c.peak = max(c.peak, float64(b.score))
			c.scored = true
		}
	}
}

func (c *candidate) summarize() {
	c.finding = finding{}
	c.updatePeak()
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
		c.rankReplies()
		if c.label != "" || all {
			list = append(list, *c)
		}
	}
	rankAccounts(list)
	return list
}

// Rank by the combined score. Image category confidence stays separate.
func rankAccounts(list []candidate) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.scored != b.scored {
			return a.scored
		}
		if a.peak != b.peak {
			return a.peak > b.peak
		}
		return a.preferred && !b.preferred
	})
}

func (c *candidate) rankReplies() {
	sort.SliceStable(c.items, func(i, j int) bool {
		a, b := c.items[i], c.items[j]
		if a.primary().before(b.primary()) {
			return true
		}
		if b.primary().before(a.primary()) {
			return false
		}
		if a.HiddenByAuthor != b.HiddenByAuthor {
			return a.HiddenByAuthor
		}
		return a.peak > b.peak
	})
	c.summarize()
}
