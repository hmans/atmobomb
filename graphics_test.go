package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/png"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestKittyGallery(t *testing.T) {
	p, _ := embeddedPolicy()
	sample := demoThread()
	pic := demoPicture()
	sample.Replies[2].Pictures = []picture{pic, pic, pic, pic}
	a := &application{phase: reviewing, review: review{p: p, mode: modeDemo, w: 112, h: 40, pos: 2, list: p.candidates(sample, false), thumbnails: &thumbnailStrip{}}, graphics: graphics{probe: true}}
	a.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if strings.Contains(a.View().Content, "▀") || a.thumbnails.first != nil {
		t.Fatal("closed details rendered images")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := a.View().Content; !strings.Contains(view, "▀") || strings.ContainsRune(view, kitty.Placeholder) {
		t.Fatal("expected blocks before probe response")
	}
	_, cmd := a.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: graphicsQueryID}, Payload: []byte("OK")})
	if cmd == nil {
		t.Fatal("no image transfer")
	}
	msg := cmd().(tea.RawMsg)
	sent := msg.Msg.(upload)
	if len(sent.frame.ids) != 4 || strings.Count(sent.commands, "U=1") != 4 {
		t.Fatal("missing virtual placements")
	}
	var encoded strings.Builder
	images := 0
	for _, part := range strings.Split(sent.commands, "\x1b_G")[1:] {
		opts, body, _ := strings.Cut(strings.TrimSuffix(part, "\x1b\\"), ";")
		if !strings.Contains(opts, "q=2") || len(body) > kitty.MaxChunkSize {
			t.Fatal("invalid chunk", opts)
		}
		encoded.WriteString(body)
		if strings.Contains(opts, "m=1") {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(encoded.String())
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 180 || img.Bounds().Dy() != 120 {
			t.Fatal("preview lost source pixels", err)
		}
		images++
		encoded.Reset()
	}
	if images != 4 {
		t.Fatal(images)
	}
	if _, cmd = a.Update(msg); cmd != nil {
		t.Fatal("repeated upload")
	}
	view := a.View().Content
	for _, id := range sent.frame.ids {
		color := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16, id>>8&255, id&255)
		if !strings.Contains(view, color+string(kitty.Placeholder)) {
			t.Fatal("missing image", id)
		}
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > a.w {
			t.Fatal("gallery overflow")
		}
	}
	_, cmd = a.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if cmd == nil {
		t.Fatal("missing zoom")
	}
	zoom := cmd().(tea.RawMsg)
	if strings.Count(zoom.Msg.(upload).commands, "d=I") != 4 {
		t.Fatal("old IDs not released")
	}
	a.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
	_, cmd = a.Update(zoom)
	if cmd == nil || strings.ContainsRune(a.View().Content, kitty.Placeholder) {
		t.Fatal("stale placement after resize")
	}
	a.Update(cmd())
	if !strings.ContainsRune(a.View().Content, kitty.Placeholder) {
		t.Fatal("no resized image")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	a.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if strings.ContainsRune(a.View().Content, kitty.Placeholder) {
		t.Fatal("image leaked to another reply")
	}
}

func TestGraphicsProbe(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "ghostty")
	t.Setenv("STY", "")
	t.Setenv("TMUX", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	if !probeGraphics() {
		t.Fatal("missing Ghostty detection")
	}
	t.Setenv("TMUX", "session")
	if probeGraphics() {
		t.Fatal("unexpected tmux passthrough")
	}
	t.Setenv("TMUX", "")
	t.Setenv("TERM_PROGRAM", "unknown")
	if probeGraphics() {
		t.Fatal("unknown terminal")
	}
}
