package main

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Render pairs of vertical pixels as half blocks.
func renderPhoto(data []byte, w, h int, mono bool) []string {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return []string{"Preview unavailable. Open the post on Bluesky."}
	}
	x, y := img.Bounds().Dx(), img.Bounds().Dy()
	width := w
	w = min(w, max(1, h*2*x/y))
	h = max(1, min(h, (w*y/x+1)/2))
	im := thumbnail(img, w, h*2)
	rows := make([]string, h)
	for j := range h {
		var line strings.Builder
		for i := range w {
			top := im.RGBAAt(i, j*2)
			bottom := im.RGBAAt(i, j*2+1)
			if mono {
				const shades = " .:-=+*#%@"
				luma := (int(top.R)+int(bottom.R))*3 + (int(top.G)+int(bottom.G))*6 + int(top.B) + int(bottom.B)
				line.WriteByte(shades[luma*len(shades)/(20*256)])
				continue
			}
			fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", top.R, top.G, top.B, bottom.R, bottom.G, bottom.B)
		}
		rows[j] = strings.Repeat(" ", max(0, (width-w)/2)) + line.String() + "\x1b[0m"
	}
	return rows
}

func (m review) currentPhoto() *picture {
	pics := m.list[m.pos].items[m.item].Pictures
	if m.imageIndex >= len(pics) {
		return nil
	}
	return &pics[m.imageIndex]
}

func (m *review) selectSimilar(pic *picture) {
	if !m.p.Images.Similarity.Enabled || len(pic.Data) == 0 {
		m.flash("Similarity unavailable")
		return
	}
	added := 0
	for i, c := range m.list {
		if m.selected[i] {
			continue
		}
	next:
		for _, r := range c.items {
			for _, other := range r.Pictures {
				if len(other.Data) > 0 && similar(pic.Hash, other.Hash, m.p.Images.Similarity.Distance) {
					m.toggle(i)
					added++
					break next
				}
			}
		}
	}
	m.flash(fmt.Sprintf("%d newly selected · inspect before blocking", added))
}

func (m *review) remember(pic *picture) {
	if !m.p.Images.Similarity.Enabled || len(pic.Data) == 0 {
		m.flash("Similarity unavailable")
		return
	}
	if m.library == nil {
		m.flash("Demo · fingerprints are not saved")
		return
	}
	res, err := m.library.Exec("INSERT OR IGNORE INTO memes VALUES(?,unixepoch())", int64(pic.Hash))
	if err != nil {
		m.flash("Could not save fingerprint")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		m.flash("Fingerprint already saved")
	} else {
		m.flash("Fingerprint saved for future scans")
	}
	pic.Known = true
}

func (m *review) photoKey(key string) {
	pic := m.currentPhoto()
	switch key {
	case "esc", "i", "enter":
		m.pictureView = false
	case "right", "l", "left", "h":
		count := len(m.list[m.pos].items[m.item].Pictures)
		step := 1
		if key == "left" || key == "h" {
			step = -1
		}
		m.imageIndex = (m.imageIndex + count + step) % count
		m.feedback = ""
		m.refreshPhoto()
	case "space", " ":
		m.toggle(m.pos)
	case "s", "S", "x":
		m.imageAction(key, pic)
	case "m":
		m.remember(pic)
	}
}

func (m review) photoPanel() []string {
	r := m.list[m.pos].items[m.item]
	pic := m.currentPhoto()
	status := "○"
	if m.selected[m.pos] {
		status = "✹"
	}
	label := fmt.Sprintf("%s Image %d/%d   @%s", status, m.imageIndex+1, len(r.Pictures), clean(m.list[m.pos].handle))
	if m.mode != modeDemo {
		label = ansi.SetHyperlink(r.Post.link()) + label + " ↗" + ansi.ResetHyperlink()
	}
	rows := []string{m.heading(), gold.Render(label), mint.Render(m.p.imageLabel(*pic))}
	if pixels := m.native.rows(r.Pictures[m.imageIndex:m.imageIndex+1], m.width(), m.h-7); pixels != nil {
		rows = append(rows, pixels...)
	} else {
		rows = append(rows, m.photoRows...)
	}
	note := clean(pic.Alt)
	if pic.Meme.Description != "" {
		note = pic.Meme.Description
	}
	if pic.Known {
		note = "🧬 Known meme   " + note
	}
	if time.Now().Before(m.until) && m.feedback != "" {
		note = m.feedback
	}
	rows = append(rows, note)
	return m.footer(rows, "←→ image  space mark  esc back", "s group  S suggest  x ignore  m remember")
}

func (m review) budgetPanel() []string {
	b := m.meter.read()
	l := m.p.Budget
	rows := []string{m.heading(), accent.Render("Reactor economics · USD")}
	for _, line := range []struct {
		name  string
		used  int64
		limit float64
	}{
		{"Run", b.Run, l.Run}, {"Day", b.Day, l.Day}, {"Month", b.Month, l.Month},
	} {
		rows = append(rows, fmt.Sprintf("%-6s %s / $%.2f", line.name, usd(line.used), line.limit))
	}
	rows = append(rows, fmt.Sprintf("Held   %s", usd(b.Held)))
	if m.h >= 14 {
		rows = append(rows, "Text   "+usd(b.Run-b.Images), "Images "+usd(b.Images), fmt.Sprintf("%d cache hits · %d unscored", b.Hits, b.Manual))
	}
	if b.Stop != "" {
		rows = append(rows, gold.Render(b.Stop))
	}
	return m.footer(rows, "esc back")
}

func (m *review) refreshPhoto() {
	if m.tooSmall() {
		return
	}
	m.photoRows = renderPhoto(m.currentPhoto().Data, m.width(), m.h-7, m.mono)
}

// Cache only the visible strip. Mascot animation must not re-decode JPEGs.
type thumbnailStrip struct {
	first         *picture
	width, height int
	mono          bool
	lines         []string
}

func (m review) inlinePictures(r evidence, w, h int, label, text string) []string {
	rows := []string{label}
	if text != "" && h > 3 {
		rows = append(rows, ansi.Truncate(text, w, "…"))
	}
	col := (w - len(r.Pictures) + 1) / len(r.Pictures)
	if h >= 3 {
		captions := make([]string, len(r.Pictures))
		for i, pic := range r.Pictures {
			caption := m.p.imageLabel(pic)
			if len(r.Pictures) > 1 && i == r.primary().image {
				caption = "❯ " + caption
			}
			captions[i] = fit(caption, col)
		}
		rows = append(rows, mint.Render(strings.Join(captions, " ")))
	}
	height := h - len(rows)
	if pixels := m.native.rows(r.Pictures, w, height); pixels != nil {
		return append(rows, pixels...)
	}
	strip := m.thumbnails
	if strip == nil {
		strip = &thumbnailStrip{}
	}
	if strip.first != &r.Pictures[0] || strip.width != w || strip.height != height || strip.mono != m.mono {
		*strip = thumbnailStrip{first: &r.Pictures[0], width: w, height: height, mono: m.mono, lines: make([]string, height)}

		for k, pic := range r.Pictures {
			lines := renderPhoto(pic.Data, col, height, m.mono)
			for i := range height {
				if k > 0 {
					strip.lines[i] += " "
				}
				line := ""
				if y := i - (height-len(lines))/2; y >= 0 && y < len(lines) {
					line = lines[y]
				}
				strip.lines[i] += fit(line, col)
			}
		}
	}
	return append(rows, strip.lines...)
}
