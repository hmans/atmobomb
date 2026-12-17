package main

import (
	"math"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

// Workers publish immutable, bounded snippets, never whole posts or JPEGs.
type scanFeed struct {
	mu            sync.Mutex
	quotes, names []string
	active        map[int]flight
}

func (f *scanFeed) add(dst *[]string, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range *dst {
		if s == text {
			return
		}
	}
	if len(*dst) == 16 {
		*dst = (*dst)[1:]
	}
	*dst = append(*dst, text)
}

func (f *scanFeed) text(raw string, meme bool) {
	if f == nil {
		return
	}
	words := strings.Fields(clean(raw[:min(len(raw), 512)]))
	kept := words[:0]
	for _, word := range words {
		if strings.Contains(word, "@") || strings.Contains(word, "://") {
			continue
		}
		kept = append(kept, word)
	}
	if len(kept) == 0 {
		return
	}
	text := strings.Join(kept, " ")
	if meme {
		f.add(&f.names, "["+ansi.Truncate(text, 30, "…")+"]")
	} else {
		f.add(&f.quotes, "“"+ansi.Truncate(text, 150, "…")+"”")
	}
}

func (f *scanFeed) hasQuotes() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.quotes) > 0
}

type flight struct {
	cycle   int
	name    bool
	content string
}
type fragment struct {
	x    int
	text string
}

func wrapFlight(text string, width, height int) []string {
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if len(lines) > height {
		lines = lines[:height]
		lines[height-1] = ansi.Truncate(lines[height-1], width-2, "") + "…”"
	}
	return lines
}

// Reserve the lower margin for a full quote. Wider screens also have
// space for alternating flights on either side of the scan panel.
func (f *scanFeed) flights(w int, lines []string, t float64) map[int]fragment {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := len(lines)
	if len(f.quotes)+len(f.names) == 0 || h < 10 {
		return nil
	}
	if f.active == nil {
		f.active = map[int]flight{}
	}
	result := map[int]fragment{}
	used := map[string]bool{}
	launch := func(i, x, y, space, height int, name bool) {
		if height < 1 || space < 12 {
			return
		}
		pool, style := f.quotes, radium
		if name {
			pool, style = f.names, gold
		}
		if len(pool) == 0 {
			return
		}
		cycle := t/(5.8+.41*float64(i%4)) + .19*float64(i)
		current := f.active[i]
		if current.content == "" || current.cycle != int(cycle) || current.name != name || used[current.content] {
			current = flight{cycle: int(cycle), name: name}
			for offset := range len(pool) {
				candidate := pool[len(pool)-1-(i+int(cycle)+offset)%len(pool)]
				if !used[candidate] && candidate != f.active[i].content {
					current.content = candidate
					break
				}
			}
			if current.content == "" {
				current.content = pool[len(pool)-1]
			}
			f.active[i] = current
		}
		if used[current.content] {
			return
		}
		used[current.content] = true
		width := min(space-2, 42, max(20, w/3))
		parts := wrapFlight(current.content, width, height)
		length := 0
		for _, part := range parts {
			length = max(length, ansi.StringWidth(part))
		}
		progress := cycle - math.Floor(cycle)
		if i%2 == 1 {
			progress = 1 - progress
		}
		// Drift slowly across the open space without slicing words at the edges.
		x += int(float64(space-length-2) * (.5 + .45*math.Sin((progress-.5)*math.Pi)))
		for j, part := range parts {
			result[y+j] = fragment{x, style.Render(" " + part + " ")}
		}
	}
	top, bottom := 1, h-2
	for bottom > 1 && strings.TrimSpace(lines[bottom-1]) == "" {
		bottom--
	}
	for top < bottom && strings.TrimSpace(lines[top]) == "" {
		top++
	}
	if bottom == 1 {
		bottom = h - 5
		top = bottom
	}
	room := min(3, h-2-bottom)
	launch(0, 0, bottom, w, room, len(f.quotes) == 0)
	if top >= 3 {
		launch(1, 0, 1, w, min(3, top-1), len(f.quotes) == 0)
	}
	side := (w-84)/2 - 4
	if side >= 16 {
		for i := 0; i < 8 && max(top, 2)+i*4+3 <= bottom; i++ {
			x := 0
			if i%2 == 1 {
				x = w - side
			}
			launch(i+2, x, max(top, 2)+i*4, side, 3, i == 2 && len(f.names) > 0)
		}
	}
	if len(f.names) > 0 && top < 3 && bottom > 1 {
		launch(12, 0, 1, w, 1, true)
	}
	return result
}

// Clip a flight to the open span so it disappears behind the foreground.
func (f fragment) paint(background string, x, width int) string {
	if f.text == "" {
		return background
	}
	left, right := max(x, f.x), min(x+width, f.x+ansi.StringWidth(f.text))
	if right-left < 4 && (left != f.x || right != f.x+ansi.StringWidth(f.text)) {
		return background
	}
	text := ansi.Cut(f.text, left-f.x, right-f.x)
	if ansi.StringWidth(text) != right-left {
		return background
	}
	return ansi.Cut(background, 0, left-x) + text + ansi.Cut(background, right-x, width)
}
