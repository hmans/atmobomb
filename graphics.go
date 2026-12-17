package main

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Only probe terminals known to support Unicode placements. A successful
// graphics query alone does not guarantee support for placeholders.
func probeGraphics() bool {
	term := os.Getenv("TERM")
	if os.Getenv("TMUX") != "" || os.Getenv("STY") != "" || strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return false
	}
	return term == "xterm-kitty" || term == "xterm-ghostty" || os.Getenv("TERM_PROGRAM") == "ghostty" || os.Getenv("KITTY_WINDOW_ID") != ""
}

const graphicsQueryID = 831042

func graphicsQuery() tea.Cmd {
	return tea.Raw(fmt.Sprintf("\x1b_Ga=q,i=%d,f=24,s=1,v=1;AAAA\x1b\\", graphicsQueryID))
}

type imageArea struct {
	first       *picture
	count, w, h int
}

type graphics struct {
	player               playback
	still                bool
	probe, enabled, busy bool
	wanted               imageArea
	data                 [][]byte
	loaded               *graphicFrame
	view                 *tea.View
}

type graphicFrame struct {
	area  imageArea
	ids   []int
	lines []string
}

type upload struct {
	frame    *graphicFrame
	commands string
}

func (u upload) String() string { return u.commands }

// Render once in Update so the layout can request exactly the visible strip.
// Bubble Tea processes RawMsg before drawing the corresponding placeholders.
func (a *application) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	g := &a.graphics
	g.receive(msg)
	model, cmd := a.update(msg)
	if a.phase != reviewing || (a.still && !g.enabled) {
		g.player.stop()
		a.review.native = nil
		return model, cmd
	}
	g.still = a.still
	a.review.native = g
	return model, g.render(a.review.View, cmd)
}

func (g *graphics) receive(msg tea.Msg) {
	g.view = nil
	switch v := msg.(type) {
	case gifFrame:
		g.player.receive(v)
	case uv.KittyGraphicsEvent:
		if g.probe && v.Options.ID == graphicsQueryID {
			g.enabled = string(v.Payload) == "OK"
			g.probe = false
		}
	case tea.ColorProfileMsg:
		if v.Profile != colorprofile.TrueColor {
			g.probe = false
			g.enabled = false
		}
	case tea.RawMsg:
		if sent, ok := v.Msg.(upload); ok {
			g.loaded = sent.frame
			g.busy = false
		}
	}
}

func (g *graphics) render(draw func() tea.View, cmd tea.Cmd) tea.Cmd {
	g.player.wanted = nil
	g.wanted = imageArea{}
	view := draw()
	g.view = &view
	if play := g.player.schedule(); play != nil {
		cmd = tea.Batch(cmd, play)
	}
	if g.busy || g.wanted.first == nil || g.loaded != nil && g.loaded.area == g.wanted {
		return cmd
	}
	g.busy = true
	area, data, previous := g.wanted, g.data, g.loaded
	return tea.Batch(cmd, func() tea.Msg {
		return tea.RawMsg{Msg: encodeFrame(area, data, previous)}
	})
}

func (g *graphics) rows(pics []picture, w, h int) []string {
	if g == nil || !g.enabled || w < len(pics) || h < 1 || h > 256 {
		return nil
	}
	area := imageArea{&pics[0], len(pics), w, h}
	if g.loaded != nil && g.loaded.area == area {
		return g.loaded.lines
	}
	g.wanted = area
	g.data = make([][]byte, len(pics))
	for i := range pics {
		g.data[i] = pics[i].Data
	}
	// Retain the previous native frame during an upload for this same GIF.
	if old := g.loaded; old != nil && area.first.clip != nil && old.area.first.clip == area.first.clip && old.area.w == w && old.area.h == h && area.count == 1 && old.area.count == 1 {
		return old.lines
	}
	return nil
}

// Keep one strip in terminal memory. Delete only our own virtual placements.
func encodeFrame(area imageArea, data [][]byte, previous *graphicFrame) upload {
	var out strings.Builder
	if previous != nil {
		for _, id := range previous.ids {
			out.WriteString(ansi.KittyGraphics(nil, "a=d", "d=I", "q=2", fmt.Sprintf("i=%d", id)))
		}
	}
	frame := &graphicFrame{area: area, lines: make([]string, area.h)}
	col := (area.w+1)/len(data) - 1
	firstID := 1 + rand.IntN(0xffffff-len(data))
	for i, raw := range data {
		lines := []string{"Preview unavailable"}
		if img, err := jpeg.Decode(bytes.NewReader(raw)); err == nil {
			id := firstID + i
			x, y := img.Bounds().Dx(), img.Bounds().Dy()
			width := min(col, max(1, (2*area.h*x+y/2)/y))
			height := min(area.h, max(1, (width*y+x)/(2*x)))
			opts := kitty.Options{ID: id, Action: kitty.TransmitAndPut, Transmission: kitty.Direct, Format: kitty.PNG, Quiet: 2, Chunk: true, VirtualPlacement: true, Columns: width, Rows: height}
			if err := kitty.EncodeGraphics(&out, img, &opts); err == nil {
				frame.ids = append(frame.ids, id)
				lines = placeholderRows(id, width, height, col)
			}
		}
		for j := range frame.lines {
			if i > 0 {
				frame.lines[j] += " "
			}
			line := ""
			if y := j - (area.h-len(lines))/2; y >= 0 && y < len(lines) {
				line = lines[y]
			}
			frame.lines[j] += fit(line, col)
		}
	}
	return upload{frame, out.String()}
}

func placeholderRows(id, width, height, col int) []string {
	prefix := strings.Repeat(" ", (col-width)/2) + fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16, id>>8&255, id&255)
	lines := make([]string, height)
	for y := range height {
		var row strings.Builder
		row.WriteString(prefix)
		for x := range width {
			row.WriteRune(kitty.Placeholder)
			row.WriteRune(kitty.Diacritic(y))
			row.WriteRune(kitty.Diacritic(x))
		}
		row.WriteString("\x1b[0m")
		lines[y] = row.String()
	}
	return lines
}
