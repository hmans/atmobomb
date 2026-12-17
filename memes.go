package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"math/bits"
	"sort"
	"strings"
	"unicode"
)

type visualGroup struct {
	digest string
	pics   []*picture
	label  memeLabel
}

func (g *visualGroup) first() *picture { return g.pics[0] }

func largestFirst(groups []*visualGroup) {
	sort.Slice(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		if len(a.pics) != len(b.pics) {
			return len(a.pics) > len(b.pics)
		}
		return a.digest < b.digest
	})
}

// Match against the most frequent exemplar, never a chain of near matches.
func (opt imageOptions) cluster(ctx context.Context, t *thread) []*visualGroup {
	exact := map[string]*visualGroup{}
	var unique []*visualGroup
	for _, r := range t.Replies {
		for i := range r.Pictures {
			pic := &r.Pictures[i]
			if len(pic.Data) == 0 {
				continue
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(pic.Data))
			g := exact[digest]
			if g == nil {
				g = &visualGroup{digest: digest}
				exact[digest] = g
				unique = append(unique, g)
			}
			g.pics = append(g.pics, pic)
		}
	}
	largestFirst(unique)
	if !opt.Similarity.Enabled {
		return unique
	}
	var groups []*visualGroup
	for _, g := range unique {
		if ctx.Err() != nil {
			return nil
		}
		best := opt.Similarity.Distance + 1
		var match *visualGroup
		for _, other := range groups {
			if d := bits.OnesCount64(g.first().Hash ^ other.first().Hash); d < best {
				best, match = d, other
			}
		}
		if match == nil {
			groups = append(groups, g)
		} else {
			match.pics = append(match.pics, g.pics...)
		}
	}
	largestFirst(groups)
	return groups
}

func templateKey(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
	name = strings.TrimSuffix(name, "meme")
	switch name {
	case "weshouldimprovesocietysomewhat", "andyetyouparticipateinsociety", "mattborsyetyouparticipateinsociety":
		return "yetyouparticipateinsociety"
	case "unknown", "none", "other", "notameme", "na":
		return ""
	}
	return name
}

func (opt imageOptions) cachedLabels(ctx context.Context, db *sql.DB, groups []*visualGroup) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meme_labels(
 digest TEXT PRIMARY KEY, fingerprint INTEGER NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL)`)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT digest,fingerprint,name,description FROM meme_labels ORDER BY digest")
	if err != nil {
		return err
	}
	defer rows.Close()
	best := make([]int, len(groups))
	for i := range best {
		best[i] = opt.Similarity.Distance + 1
	}
	for rows.Next() {
		var digest string
		var hash int64
		var label memeLabel
		if err := rows.Scan(&digest, &hash, &label.Name, &label.Description); err != nil {
			return err
		}
		for i, g := range groups {
			d := bits.OnesCount64(g.first().Hash ^ uint64(hash))
			if digest == g.digest {
				d = -1
			} else if !opt.Similarity.Enabled {
				continue
			}
			if d < best[i] {
				g.label = label
				best[i] = d
			}
		}
	}
	return rows.Err()
}

// Read local names before scoring. Paid requests still wait for moderation.
func (opt imageOptions) prepareGroups(ctx context.Context, db *sql.DB, t *thread) []*visualGroup {
	groups := opt.cluster(ctx, t)
	if !opt.Enabled || len(groups) == 0 {
		return groups
	}
	if err := opt.cachedLabels(ctx, db, groups); err != nil {
		t.MemeStatus = "Meme cache unavailable"
		return groups
	}
	for _, g := range groups {
		t.feed.text(g.label.Name, true)
	}
	return groups
}

// Run after moderation so optional names cannot crowd out rule scoring.
// Only one batch is in flight. Its full reservation must fit both budgets.
func (opt imageOptions) nameGroups(ctx context.Context, db *sql.DB, b *meter, key string, groups []*visualGroup, progress report, feed *scanFeed) string {
	var pending []*visualGroup
	for _, g := range groups {
		if g.label.title() == "" {
			pending = append(pending, g)
		}
	}
	if len(pending) == 0 {
		return ""
	}
	if key == "" {
		return "Local groups · no new names"
	}
	start := b.read()
	limit := int64(opt.MemeBudget * dollar)
	if limit == 0 || start.Stop != "" || b.limits.Run == 0 || b.limits.Day == 0 || b.limits.Month == 0 {
		return "Meme budget unavailable"
	}
	quote, err := memeQuote(ctx)
	if err != nil {
		return "Meme pricing unavailable"
	}
	for i := 0; i < len(pending); i += memeBatch {
		if b.read().Run-start.Run+quote.max > limit {
			return "Meme budget limit"
		}
		batch := pending[i:min(i+memeBatch, len(pending))]
		progress.update(analyze, i, len(pending), fmt.Sprintf("Naming images %d / %d", i+len(batch), len(pending)))
		labels, err := identifyMemes(ctx, b, key, quote, batch)
		if err != nil {
			return "Meme naming stopped"
		}
		for j, g := range batch {
			g.label = labels[j]
			if templateKey(g.label.Name) == "" {
				g.label.Name = ""
			}
			feed.text(g.label.Name, true)
			_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO meme_labels VALUES(?,?,?,?)", g.digest, int64(g.first().Hash), g.label.Name, g.label.Description)
			if err != nil {
				return "Meme cache write failed"
			}
		}
	}
	return ""
}

func (opt imageOptions) organize(ctx context.Context, db *sql.DB, b *meter, key string, t *thread, groups []*visualGroup, progress report) {
	if len(groups) == 0 {
		return
	}
	if opt.Enabled && t.MemeStatus == "" {
		t.MemeStatus = opt.nameGroups(ctx, db, b, key, groups, progress, t.feed)
	}
	for _, g := range groups {
		id := g.digest
		if name := templateKey(g.label.Name); name != "" {
			id = "name:" + name
		}
		for _, pic := range g.pics {
			pic.Group = id
			pic.Meme = g.label
		}
	}
	progress.update(analyze, len(groups), len(groups), fmt.Sprintf("%d image clusters", len(groups)))
}
