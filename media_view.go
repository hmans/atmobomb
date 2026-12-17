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

func (m *review) enlarge() {
	m.imageIndex = m.list[m.pos].items[m.item].primary().image
	if m.currentPhoto() == nil {
		m.flash("No image on this reply")
		return
	}
	m.pictureView = true
	m.feedback = ""
	m.refreshPhoto()
}

func (m *review) photoKey(key string) {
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

	}
}

func (m review) photoPanel() []string {
	r := m.list[m.pos].items[m.item]
	pic := m.currentPhoto()
	status := "[ ]"
	if m.selected[m.pos] {
		status = "[x]"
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
		note = "Known meme   " + note
	}
	if time.Now().Before(m.until) && m.feedback != "" {
		note = m.feedback
	}
	rows = append(rows, note)
	actions := "esc back"
	if m.mode != modeDemo {
		actions = "o open post  " + actions
	}
	return m.footer(rows, "←→ image  space select", actions)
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

func (m review) pictureRows(pics []picture, w, height int) []string {
	col := (w - len(pics) + 1) / len(pics)
	if pixels := m.native.rows(pics, w, height); pixels != nil {
		return pixels
	}
	strip := m.thumbnails
	if strip == nil {
		strip = &thumbnailStrip{}
	}
	if strip.first != &pics[0] || strip.width != w || strip.height != height || strip.mono != m.mono {
		*strip = thumbnailStrip{first: &pics[0], width: w, height: height, mono: m.mono, lines: make([]string, height)}

		for k, pic := range pics {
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
	return strip.lines
}
