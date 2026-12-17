package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"

	"github.com/charmbracelet/x/ansi"
)

// Only keep the selected JPEG and its rendered thumbnail in memory.
type gallery struct {
	keys       map[string][]byte
	group      string
	pics       []picture
	thumbnails thumbnailStrip
	zoom, mono bool
}

// Picture keys identify a URL and resolution. Labels identify JPEG content.
// Index existing downloads once, without fetching or reclassifying anything.
func pictureKeys(ctx context.Context, db *sql.DB) (map[string][]byte, error) {
	if _, err := db.ExecContext(ctx, pictureSchema+`
 CREATE TABLE IF NOT EXISTS picture_digests(hash BLOB PRIMARY KEY,digest TEXT NOT NULL);
 DELETE FROM picture_digests WHERE hash NOT IN (SELECT hash FROM pictures);`); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT hash,data FROM pictures WHERE hash NOT IN (SELECT hash FROM picture_digests)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct {
		hash   []byte
		digest string
	}
	var missing []key
	for rows.Next() {
		var hash []byte
		var data sql.RawBytes
		if err := rows.Scan(&hash, &data); err != nil {
			return nil, err
		}
		missing = append(missing, key{hash, fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		for _, k := range missing {
			if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO picture_digests VALUES(?,?)", k.hash, k.digest); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	rows, err = db.QueryContext(ctx, "SELECT digest,hash FROM picture_digests")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := map[string][]byte{}
	for rows.Next() {
		var digest string
		var hash []byte
		if err := rows.Scan(&digest, &hash); err != nil {
			return nil, err
		}
		keys[digest] = hash
	}
	return keys, rows.Err()
}

func savedMemes(ctx context.Context, db, images *sql.DB, p policy) ([]memeRow, map[string][]byte, error) {
	hashes := map[string][]byte{}
	if p.Images.Cache {
		var err error
		hashes, err = pictureKeys(ctx, images)
		if err != nil {
			return nil, nil, err
		}
	}
	// A template can have both an old still and a newly cached animation.
	animated := map[string]bool{}
	if len(hashes) > 0 {
		clips, err := images.QueryContext(ctx, "SELECT digest FROM picture_digests JOIN animations USING(hash)")
		if err != nil {
			return nil, nil, err
		}
		defer clips.Close()
		for clips.Next() {
			var digest string
			if err := clips.Scan(&digest); err != nil {
				return nil, nil, err
			}
			animated[digest] = true
		}
		if err := clips.Err(); err != nil {
			return nil, nil, err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT digest,name,description,'' FROM meme_labels
 UNION ALL SELECT digest,'',title,template FROM visual_vectors WHERE template<>'' AND digest NOT IN (SELECT digest FROM meme_labels)
 ORDER BY 2 COLLATE NOCASE,3 COLLATE NOCASE,1`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	keys := map[string][]byte{}
	var r review
	r.p = p
	for rows.Next() {
		var pic picture
		var digest string
		if err := rows.Scan(&digest, &pic.Meme.Name, &pic.Meme.Description, &pic.Group); err != nil {
			return nil, nil, err
		}
		if name := templateKey(pic.Meme.Name); name != "" {
			pic.Group = "name:" + name
		} else if pic.Group == "" {
			pic.Group = digest
		}
		if hash := hashes[digest]; hash != nil && (keys[pic.Group] == nil || animated[digest]) {
			keys[pic.Group] = hash
		}
		if pic.Meme.title() != "" || p.preferences[pic.Group] != "" {
			r.catalog = append(r.catalog, pic)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	r.indexMemes("")
	return r.memes, keys, nil
}

func (m *desk) preparePreview() {
	p := m.page()
	if len(p.rows) == 0 {
		return
	}
	group := p.rows[p.pos].value
	g := &m.gallery
	if group == g.group {
		return
	}
	g.group = group
	g.pics = nil
	g.thumbnails = thumbnailStrip{}
	for _, row := range m.memes {
		if row.pic.Group != group {
			continue
		}
		pic := row.pic
		if hash := g.keys[group]; len(hash) > 0 {
			db, err := cache()
			if err != nil {
				m.notice = err.Error()
				return
			}
			defer db.Close()
			var animated bool
			err = db.QueryRowContext(m.ctx, "SELECT data, EXISTS(SELECT 1 FROM animations WHERE hash=?) FROM pictures WHERE hash=? AND created>=unixepoch()-604800", hash, hash).Scan(&pic.Data, &animated)
			if animated {
				pic.clip = &gifSource{key: hash}
			}
			if err != nil && err != sql.ErrNoRows {
				m.notice = err.Error()
			}
		}
		g.pics = []picture{pic}
		return
	}
}

func (m *desk) galleryRows(header string, w int) []string {
	p := m.page()
	g := &m.gallery
	h := m.h - 3
	hint := "↑↓ move   enter zoom   / search   esc back   q quit"
	rate := "+ good   - bad   0 reset"
	if m.query != "" {
		hint = "↑↓ move   enter zoom   / search   esc reset"
	}
	if g.zoom {
		hint = "↑↓ move   esc close   q quit"
	}
	if m.input != nil {
		hint = "enter search   esc cancel"
		rate = "/ " + m.input.text + "▏"
	}
	if m.notice != "" {
		rate = clean(m.notice)
	}
	body := []string{header}
	title := fmt.Sprintf("%s  %d/%d", library, min(p.pos+1, len(p.rows)), len(p.rows))
	if m.query != "" {
		title += "  / " + clean(m.query)
	}
	if len(p.rows) == 0 {
		msg := "No saved memes yet."
		if m.query != "" {
			msg = "No matching memes."
		}
		body = append(body, panel(title, w, h, []string{muted.Render(msg)})...)
	} else {
		row := p.rows[p.pos]
		if !g.zoom {
			top := listPanelHeight(h, len(p.rows))
			start := max(0, min(p.pos-(top-2)/2, len(p.rows)-(top-2)))
			var list []string
			for i := start; i < start+top-2; i++ {
				item := p.rows[i]
				name := "  " + fit(clean(item.label), w-14)
				if i == p.pos {
					name = focus.Render("❯ " + name[2:])
				}
				badge := muted.Render("—")
				if item.hint == "BAD" {
					badge = badRating
				} else if item.hint == "GOOD" {
					badge = mint.Render("GOOD")
				}
				list = append(list, name+"  "+badge)
			}
			body = append(body, panel(title, w, top, list)...)
			h -= top
		}
		var preview []string
		if len(g.pics) > 0 {
			pic := g.pics[0]
			if desc := pic.Meme.Description; desc != "" && desc != row.label && !g.zoom && h >= 8 {
				preview = postExcerpt(desc, w-4, 2)
			}
			if len(pic.Data) > 0 {
				r := review{thumbnails: &g.thumbnails, mono: g.mono}
				r.native = &m.graphics
				preview = append(preview, r.pictureRows(g.pics, w-4, h-2-len(preview))...)
			} else {
				msg := "Image not in local cache"
				if !m.o.demo && !m.p.Images.Cache {
					msg = "Image cache disabled"
				}
				preview = append(preview, muted.Render(msg))
			}
		}
		label := clean(row.label)
		if len(g.pics) > 0 && g.pics[0].clip != nil {
			label = "GIF  " + label
		}
		body = append(body, panel(label+"  ·  "+row.hint, w, h, preview)...)
	}
	if w < 52 && m.input == nil && !g.zoom {
		hint = "↑↓  i zoom  / search  esc back"
	}
	return append(body, mint.Render(ansi.Truncate(rate, w, "…")), hint)
}
