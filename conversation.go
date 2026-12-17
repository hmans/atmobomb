package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func authorLabel(label, handle string) string {
	if handle != "" {
		return label + "  @" + clean(handle)
	}
	return label
}

func (m review) parentLabel(r evidence) string {
	if r.ParentURI == m.root.URI {
		return authorLabel("Original post", r.ParentHandle)
	}
	return authorLabel("In reply to", r.ParentHandle)
}

// Keep line breaks from the post, wrap at words and signal omitted text.
func postExcerpt(text string, width, limit int) []string {
	var lines []string
	for _, paragraph := range strings.Split(strings.TrimSpace(text), "\n") {
		lines = append(lines, strings.Split(ansi.Wrap(clean(paragraph), width, ""), "\n")...)
		if len(lines) > limit {
			lines = lines[:limit]
			lines[limit-1] = ansi.Truncate(lines[limit-1], width-1, "") + "…"
			break
		}
	}
	return lines
}

func (m review) detailLines(w, height int) []string {
	c := m.list[m.pos]
	r := c.items[m.item]
	p := r.Post
	reason := r.summary()
	var lines []string
	section := func(label, body string) {
		for _, part := range strings.Split(ansi.Wrap(clean(label), w, ""), "\n") {
			lines = append(lines, muted.Bold(true).Render(part))
		}
		if body == "" {
			body = "(no text)"
		}
		for _, line := range strings.Split(body, "\n") {
			for _, part := range strings.Split(ansi.Wrap(clean(line), w, ""), "\n") {
				lines = append(lines, muted.Render(part))
			}
		}
		lines = append(lines, "")
	}
	if r.ParentURI != m.root.URI && m.root.URI != "" {
		section(authorLabel("Original post", m.root.Author.Handle), m.root.Record.Text)
	}
	if r.ParentURI != "" || r.Parent != "" || r.ParentHandle != "" {
		section(m.parentLabel(r), r.Parent)
	}
	// Keep the author's words and attachments together, apart from our analysis.
	rail := mint.Render("▌") + "  "
	inner := w - ansi.StringWidth(rail)
	name := "@" + clean(c.handle)
	var meta []string
	if len(c.items) > 1 {
		meta = append(meta, fmt.Sprintf("Reply %d/%d", m.item+1, len(c.items)))
	}
	if len(r.Pictures) == 1 && r.Pictures[0].clip != nil {
		meta = append(meta, "GIF")
	}
	if len(r.Pictures) > 1 {
		meta = append(meta, fmt.Sprintf("Images ×%d", len(r.Pictures)))
	}
	if len(r.Pictures) > 0 {
		group := r.Pictures[r.primary().image].Group
		if count := len(m.groups[group]); count > 1 {
			meta = append(meta, fmt.Sprintf("×%d accounts", count))
		}
	}
	title := mint.Bold(true).Render(name)
	if r.HiddenByAuthor {
		title += "  " + hiddenTag
	}
	if len(meta) > 0 {
		title += "  " + muted.Render(strings.Join(meta, "  ·  "))
	}
	for _, line := range strings.Split(ansi.Wrap(title, inner, ""), "\n") {
		lines = append(lines, rail+line)
	}
	text := p.Record.Text
	if strings.TrimSpace(text) == "" && len(r.Pictures) == 0 {
		text = "(no text)"
	}
	if strings.TrimSpace(text) != "" {
		for _, paragraph := range strings.Split(text, "\n") {
			for _, line := range strings.Split(ansi.Wrap(clean(paragraph), inner, ""), "\n") {
				lines = append(lines, rail+replyText.Render(line))
			}
		}
	}
	if len(r.Pictures) > 0 {
		imageHeight := max(3, min(18, height-len(lines)-2))
		if len(lines) >= m.scroll+height || len(lines)+imageHeight <= m.scroll {
			lines = append(lines, make([]string, imageHeight)...)
		} else {
			for _, line := range m.pictureRows(r.Pictures, inner, imageHeight) {
				lines = append(lines, rail+line)
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, strings.Split(ansi.Wrap(muted.Render("Reason")+"  "+gold.Render(clean(reason)), w, ""), "\n")...)
	lines = append(lines, "")
	if r.HiddenByAuthor {
		section("Hidden by thread author", fmt.Sprintf("Minimum review score %.2f · No automatic selection", hiddenReplyFloor))
	}
	for i, pic := range r.Pictures {
		label := fmt.Sprintf("Image %d", i+1)
		action := m.p.memeRule(pic).Action
		if action != "" {
			label += " · " + action
		}
		var info []string
		if b := pic.bad; b != nil {
			info = append(info, b.details())
		}
		if len(r.Pictures) > 1 || action != "" {
			info = append(info, m.p.imageLabel(pic))
		}
		if desc := pic.Meme.Description; desc != "" && desc != m.p.imageLabel(pic) {
			info = append(info, desc)
		}
		if pic.Alt != "" && pic.Alt != pic.Meme.Description {
			info = append(info, "Alt: "+pic.Alt)
		}
		if len(info) > 0 {
			section(label, strings.Join(info, "\n"))
		}
	}
	if len(c.items) > 1 {
		var more []string
		for i, other := range c.items {
			if i != m.item && len(other.reasons) > 0 {
				more = append(more, fmt.Sprintf("Reply %d · %s", i+1, other.summary()))
			}
		}
		if len(more) > 0 {
			section("Other replies", strings.Join(more, "\n"))
		}
	}
	if r.scored {
		var scores []string
		for _, cat := range m.p.categories {
			if v, ok := r.Scores[cat.ID]; ok {
				scores = append(scores, fmt.Sprintf("%s %.1f%%  (threshold %.1f%%)", strings.ToUpper(cat.Rating)+" · "+cat.Name, v*100, cat.Threshold*100))
			}
		}
		if len(scores) > 0 {
			section("Category scores", strings.Join(scores, "\n"))
		}
	}
	if m.mode != modeDemo {
		link := ansi.SetHyperlink(p.link()) + muted.Render("Open on Bluesky (o) ↗") + ansi.ResetHyperlink()
		lines = append(lines, link, "")
	}
	return lines[:len(lines)-1]
}
