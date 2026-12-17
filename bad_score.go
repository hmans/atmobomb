package main

import (
	"fmt"
	"strings"
)

// A display hint only. Similarity must never supply a meme rating.
type badMatch struct {
	score               float32
	title, goodTitle    string
	bad, good, baseline float32
	relative            bool
}

type imageReferences struct {
	bad, good []visualEntry
	means     map[string][]float32
	sum       []float32
}

// Each template gets one vote, regardless of how many variants we saved.
// Keep the sum so each comparison can leave out the target's entire group.
func (m *review) imageReferences() imageReferences {
	groups := m.visual.byGroup()
	refs := imageReferences{means: map[string][]float32{}}
	for _, e := range m.visual.entries {
		switch m.p.memeRule(picture{Group: e.group}).Action {
		case "suggest":
			refs.bad = append(refs.bad, e)
		case "ignore":
			refs.good = append(refs.good, e)
		}
		if refs.means[e.group] != nil {
			continue
		}
		if refs.sum == nil {
			refs.sum = make([]float32, len(e.vector))
		}
		mean := make([]float32, len(e.vector))
		for _, v := range groups[e.group] {
			for j, x := range v {
				mean[j] += x / float32(len(groups[e.group]))
			}
		}
		refs.means[e.group] = mean
		for j, x := range mean {
			refs.sum[j] += x
		}
	}
	return refs
}

func nearestImage(vector []float32, examples []visualEntry) (float32, string) {
	var title string
	best := float32(-2)
	for _, e := range examples {
		if sim := cosine(vector, e.vector); sim > best {
			best, title = sim, e.title
		}
	}
	return min(1, max(0, best)), strings.Join(strings.Fields(clean(title)), " ")
}

func (refs imageReferences) match(pic picture) *badMatch {
	b := &badMatch{}
	b.bad, b.title = nearestImage(pic.vector, refs.bad)
	b.good, b.goodTitle = nearestImage(pic.vector, refs.good)
	n := len(refs.means)
	sum := cosine(pic.vector, refs.sum)
	if own := refs.means[pic.Group]; own != nil {
		sum -= cosine(pic.vector, own)
		n--
	}
	// With very few templates use raw similarity until a baseline is available.
	if n >= 5 {
		b.relative = true
		b.baseline = min(1, max(0, sum/float32(n)))
	}
	// Only excess similarity to BAD counts. A closer GOOD cancels the hint.
	if b.baseline < 1 {
		excess := max(0, b.bad-max(b.baseline, b.good))
		b.score = excess / (1 - b.baseline)
	}
	return b
}

func (b badMatch) details() string {
	lines := []string{fmt.Sprintf("BAD score %.2f", b.score), fmt.Sprintf("Closest BAD  %.2f  %s", b.bad, b.title)}
	if b.goodTitle != "" {
		lines = append(lines, fmt.Sprintf("Closest GOOD  %.2f  %s", b.good, b.goodTitle))
	}
	if b.relative {
		lines = append(lines, fmt.Sprintf("Library average  %.2f", b.baseline))
	}
	return strings.Join(lines, "\n")
}

func (m *review) scoreImages() {
	if m.visual == nil {
		return
	}
	refs := m.imageReferences()
	// All copies of the representative share the same immutable vector.
	cache := map[*float32]*badMatch{}
	for _, list := range [][]candidate{m.list, m.hidden} {
		for idx, c := range list {
			for _, r := range c.items {
				for i := range r.Pictures {
					pic := &r.Pictures[i]
					pic.bad = nil
					if len(pic.vector) == 0 || len(refs.bad) == 0 || m.p.memeRule(*pic).Action != "" {
						continue
					}
					key := &pic.vector[0]
					if cache[key] == nil {
						cache[key] = refs.match(*pic)
					}
					pic.bad = cache[key]
				}
			}
			list[idx].updatePeak()
		}
	}
}

func strongestBad(pics []picture, best *badMatch) *badMatch {
	for _, pic := range pics {
		if pic.bad != nil && (best == nil || pic.bad.score > best.score) {
			best = pic.bad
		}
	}
	return best
}
