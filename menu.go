package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type menuAction struct {
	label, note string
	run         func()
}

func (m *review) menuPhoto() *picture {
	if m.pictureView {
		return m.currentPhoto()
	}
	if m.showMemes {
		ref := m.memes[m.groupPos].members[m.member]
		return &m.list[ref.account].items[ref.reply].Pictures[ref.index]
	}
	r := m.list[m.pos].items[m.item]
	if len(r.Pictures) == 0 {
		return nil
	}
	return &r.Pictures[r.primary().image]
}

func (m *review) enlarge() {
	if m.showMemes {
		m.memeKey("i")
		return
	}
	m.imageIndex = m.list[m.pos].items[m.item].primary().image
	if m.currentPhoto() == nil {
		m.flash("No image on this reply")
		return
	}
	m.pictureView = true
	m.feedback = ""
	m.refreshPhoto()
}

func (m *review) actions() []menuAction {
	var options []menuAction
	add := func(label, note string, fn func()) { options = append(options, menuAction{label, note, fn}) }
	if pic := m.menuPhoto(); pic != nil && len(pic.Data) > 0 {
		if !m.pictureView {
			add("Enlarge image", "Use ← → to choose a different image.", m.enlarge)
		}
		if pic.Group != "" || m.p.Images.Similarity.Enabled {
			label := "Select similar images once"
			if n := len(m.groups[pic.Group]); n > 0 {
				label = fmt.Sprintf("Select group once (%d)", n)
			}
			add(label, "Adds these accounts to this review only.", func() { m.pickGroup(pic) })
		}
		if pic.Group != "" {
			switch m.p.preferences[pic.Group] {
			case "suggest", "ignore":
				add("Reset meme preference", "Remove the saved choice and use your config.", func() { m.setPreference(pic, "") })
			}
			if m.p.preferences[pic.Group] != "suggest" {
				add("Always select this meme", "Preselect accounts now and on future scans. Confirm each block list yourself.", func() { m.setPreference(pic, "suggest") })
			}
			if m.p.preferences[pic.Group] != "ignore" {
				add("Ignore this meme", "Skip this meme now and in future scans. Other rules still apply.", func() { m.setPreference(pic, "ignore") })
			}
		}
		if m.p.Images.Similarity.Enabled && !pic.Known && m.library != nil {
			add("Label similar images", "Remember this image for future scans without selecting accounts.", func() { m.remember(pic) })
		}
	}
	if len(m.memes) > 0 && !m.pictureView {
		label := "Browse meme groups"
		if m.showMemes {
			label = "Back to accounts"
		}
		add(label, "Switch views without changing your selection.", func() { m.detail = false; m.showMemes = !m.showMemes })
	}
	add("Restore automatic picks", "Replace your selection with rule hits and saved meme picks.", m.selectSuggestions)
	add("Clear selection", "Deselect all accounts in this review.", func() { m.selected = nil })
	if m.meter != nil {
		add("Show costs", "Check OpenRouter spending and limits.", func() { m.costs = true })
	}
	add("Keyboard help", "See how review and confirmation work.", func() { m.help = true; m.helpOffset = 0 })
	return options
}

func (m *review) menuKey(key string) {
	options := m.actions()
	switch key {
	case "up", "k":
		m.menuPos = max(0, m.menuPos-1)
	case "down", "j":
		m.menuPos = min(len(options)-1, m.menuPos+1)
	case "esc", "m":
		m.menu = false
	case "enter":
		m.menu = false
		options[m.menuPos].run()
	}
}

func (m review) menuPanel() []string {
	w := m.width()
	title := "Menu"
	if pic := m.menuPhoto(); pic != nil {
		title += "  ·  " + m.p.imageLabel(*pic)
		switch m.p.preferences[pic.Group] {
		case "suggest":
			title += "  ·  Auto-selected"
		case "ignore":
			title += "  ·  Ignored"
		}
	}
	rows := []string{m.heading(), gold.Render(title)}
	options := m.actions()
	count := min(len(options), m.h-7)
	start := max(0, min(m.menuPos-count/2, len(options)-count))
	for i := start; i < start+count; i++ {
		line := "  " + options[i].label
		if i == m.menuPos {
			line = focus.Render(fit("❯ "+options[i].label, w))
		}
		rows = append(rows, line)
	}
	rows = append(rows, ruleLine(w))
	note := strings.Split(ansi.Wrap(options[m.menuPos].note, w, ""), "\n")
	rows = append(rows, note[:min(len(note), m.h-len(rows)-2)]...)
	return m.footer(rows, "↑↓ move  ↵ choose  esc back")
}
