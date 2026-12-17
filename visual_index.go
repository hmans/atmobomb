package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	visualModel    = "google/gemini-embedding-2"
	visualProvider = "google-vertex/global"
	visualDims     = 768
	visualPrice    = 450
	queryPrice     = 200
)

type visualEntry struct {
	digest, group, title string
	vector               []float32
}
type visualIndex struct {
	ctx       context.Context
	db        *sql.DB
	meter     *meter
	key       string
	remaining int64
	entries   []visualEntry
}

func visualQuote(ctx context.Context) error {
	var res struct{ Data struct{ Endpoints []rate } }
	if err := request(ctx, router+"models/"+visualModel+"/endpoints", "", nil, &res); err != nil {
		return err
	}
	for _, r := range res.Data.Endpoints {
		if r.Provider != visualProvider || r.Context != 8192 || r.Pricing["prompt"] == nil || r.Pricing["image"] == nil || r.Pricing["completion"] == nil {
			continue
		}
		for k, raw := range r.Pricing {
			// The input builder only accepts text or JPEG. No audio or file inputs.
			if k == "audio" {
				continue
			}
			var n json.Number
			if json.Unmarshal(raw, &n) != nil {
				return fmt.Errorf("invalid visual price")
			}
			price, err := nano(n.String())
			ceiling := map[string]int64{"prompt": queryPrice, "image": visualPrice}[k]
			if err != nil || price > ceiling {
				return fmt.Errorf("unsupported visual price")
			}
		}
		return nil
	}
	return fmt.Errorf("visual provider unavailable")
}

func (v *visualIndex) capacity(price int64) int {
	if v.key == "" || v.remaining <= 0 || v.meter == nil {
		return 0
	}
	s, l := v.meter.read(), v.meter.limits
	if s.Stop != "" {
		return 0
	}
	left := min(v.remaining, int64(l.Run*dollar)-s.Run, int64(l.Day*dollar)-s.Day, int64(l.Month*dollar)-s.Month)
	return max(0, int(left/(8192*price)))
}

func (v *visualIndex) embed(input any, n int, image bool) ([][]float32, error) {
	price := int64(queryPrice)
	if image {
		price = visualPrice
	}
	if v.capacity(price) < n {
		return nil, fmt.Errorf("visual budget unavailable")
	}
	body := obj{"model": visualModel, "dimensions": visualDims, "encoding_format": "float", "input": input,
		"provider": obj{"only": []string{visualProvider}, "allow_fallbacks": false,
			"max_price": obj{"prompt": queryPrice / 1000.0, "image": visualPrice / float64(dollar), "completion": 0, "request": 0}}}
	start := v.meter.read().Run
	vectors, err := requestVectors(v.ctx, v.meter, v.key, body, n, visualDims, price, image)
	v.remaining -= v.meter.read().Run - start
	return vectors, err
}

func (v *visualIndex) save(e visualEntry) error {
	_, err := v.db.ExecContext(v.ctx, "INSERT OR REPLACE INTO visual_vectors VALUES(?,?,?,?,?,?)", visualModel, visualDims, e.digest, e.group, e.title, encodeVector(e.vector))
	return err
}

func (v *visualIndex) query(text string) []float32 {
	digest := fmt.Sprintf("query:%x", sha256.Sum256([]byte(text)))
	var blob []byte
	err := v.db.QueryRowContext(v.ctx, "SELECT vector FROM visual_vectors WHERE model=? AND dims=? AND digest=?", visualModel, visualDims, digest).Scan(&blob)
	if err == nil {
		if vector := decodeVector(blob, visualDims); vector != nil {
			v.meter.hit()
			return vector
		}
	} else if err != sql.ErrNoRows {
		return nil
	}
	if v.capacity(queryPrice) == 0 || visualQuote(v.ctx) != nil {
		return nil
	}
	vectors, err := v.embed(text, 1, false)
	if err != nil {
		return nil
	}
	_ = v.save(visualEntry{digest: digest, vector: vectors[0]})
	return vectors[0]
}

func (v *visualIndex) load() error {
	rows, err := v.db.QueryContext(v.ctx, "SELECT digest,template,title,vector FROM visual_vectors WHERE model=? AND dims=? AND template<>'' ORDER BY digest", visualModel, visualDims)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e visualEntry
		var blob []byte
		if err := rows.Scan(&e.digest, &e.group, &e.title, &blob); err != nil {
			return err
		}
		if e.vector = decodeVector(blob, visualDims); e.vector != nil {
			v.entries = append(v.entries, e)
		}
	}
	return rows.Err()
}

// One embedding per local image cluster. Template IDs are still assigned
// by the existing naming pipeline, never by vector similarity.
func (v *visualIndex) index(groups []*visualGroup, log report) string {
	v.entries = nil
	if v.load() != nil {
		return "Image index unavailable"
	}
	known := map[string]int{}
	for i, e := range v.entries {
		known[e.digest] = i
	}
	var missing []*visualGroup
	for _, g := range groups {
		if i, ok := known[g.digest]; ok {
			v.meter.hit()
			e := &v.entries[i]
			for _, pic := range g.pics {
				pic.vector = e.vector
			}
			if e.group != g.first().Group || g.label.title() != "" && e.title != g.label.title() {
				e.group = g.first().Group
				if g.label.title() != "" {
					e.title = g.label.title()
				}
				if v.save(*e) != nil {
					return "Image index write failed"
				}
			}
		} else {
			missing = append(missing, g)
		}
	}
	if len(groups) == 0 {
		return ""
	}
	status := func() string { return fmt.Sprintf("Image vectors %d/%d", len(groups)-len(missing), len(groups)) }
	if len(missing) == 0 || v.capacity(visualPrice) == 0 {
		return status()
	}
	if visualQuote(v.ctx) != nil {
		return status() + " · price unavailable"
	}
	for len(missing) > 0 {
		n := min(4, len(missing), v.capacity(visualPrice))
		if n == 0 {
			break
		}
		log.update(analyze, len(groups)-len(missing), len(groups), status())
		var input []obj
		for _, g := range missing[:n] {
			url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(g.first().Data)
			input = append(input, obj{"content": []obj{{"type": "image_url", "image_url": obj{"url": url}}}})
		}
		vectors, err := v.embed(input, n, true)
		if err != nil {
			return status() + " · stopped"
		}
		for i, vector := range vectors {
			g := missing[i]
			title := g.label.title()
			if title == "" {
				title = "Image " + g.digest[:8]
			}
			e := visualEntry{g.digest, g.first().Group, title, vector}
			if v.save(e) != nil {
				return status() + " · cache error"
			}
			v.entries = append(v.entries, e)
			for _, pic := range g.pics {
				pic.vector = vector
			}
		}
		missing = missing[n:]
	}
	return status()
}

func (v *visualIndex) byGroup() map[string][][]float32 {
	groups := map[string][][]float32{}
	for _, e := range v.entries {
		groups[e.group] = append(groups[e.group], e.vector)
	}
	return groups
}

// Similarity is display-only. The nearest BAD image never supplies a rating.
type badMatch struct {
	score int
	title string
}

func (m *review) scoreImages() {
	if m.visual == nil {
		return
	}
	var bad []visualEntry
	for _, e := range m.visual.entries {
		if m.p.memeRule(picture{Group: e.group}).Action == "suggest" {
			bad = append(bad, e)
		}
	}
	// All copies of the representative share the same immutable vector.
	cache := map[*float32]*badMatch{}
	for _, list := range [][]candidate{m.list, m.hidden} {
		for _, c := range list {
			for _, r := range c.items {
				for i := range r.Pictures {
					pic := &r.Pictures[i]
					pic.bad = nil
					if len(pic.vector) == 0 || len(bad) == 0 || m.p.memeRule(*pic).Action != "" {
						continue
					}
					key := &pic.vector[0]
					if cache[key] == nil {
						nearest := bad[0]
						best := cosine(pic.vector, nearest.vector)
						for _, e := range bad[1:] {
							if sim := cosine(pic.vector, e.vector); sim > best {
								best, nearest = sim, e
							}
						}
						cache[key] = &badMatch{int(100*min(1, max(0, best)) + .5), strings.Join(strings.Fields(clean(nearest.title)), " ")}
					}
					pic.bad = cache[key]
				}
			}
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

// Compare text and images only in Gemini's shared space. The regular text
// clusters keep their existing vectors. Only unassigned replies can join.
func (v *visualIndex) linkThemes(t *thread, groups []*visualGroup) {
	if len(groups) == 0 || len(v.entries) == 0 {
		return
	}
	var labels []*themeLabel
	seen := map[string]bool{}
	for _, r := range t.Replies {
		if r.Theme != nil && !seen[r.Theme.id] {
			labels = append(labels, r.Theme)
			seen[r.Theme.id] = true
		}
	}
	if len(labels) == 0 {
		return
	}
	var targets []*reply
	for i := range t.Replies {
		r := &t.Replies[i]
		if r.Theme != nil || strings.TrimSpace(r.Post.Record.Text) != "" {
			continue
		}
		for _, pic := range r.Pictures {
			if len(pic.vector) > 0 {
				targets = append(targets, r)
				break
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	best := map[*reply]float32{}
	for _, label := range labels {
		query := v.query(label.name)
		if query == nil {
			continue
		}
		for _, r := range targets {
			for _, pic := range r.Pictures {
				if score := cosine(pic.vector, query); score > max(.78, best[r]) {
					best[r] = score
					r.Theme = label
				}
			}
		}
	}
}
