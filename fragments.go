package main

import (
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

// Workers publish immutable, bounded snippets, never whole posts or JPEGs.
type scanFeed struct {
	mu                    sync.Mutex
	quotes, names, images []string
	active                map[int]flight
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
	text := ansi.Truncate(strings.Join(kept, " "), 28, "…")
	if meme {
		f.add(&f.names, "["+text+"]")
	} else {
		f.add(&f.quotes, "“"+text+"”")
	}
}

// Downsample while the fingerprint decoder still has the source pixels.
func (f *scanFeed) picture(img image.Image) {
	if f == nil {
		return
	}
	const w, h = 12, 4
	small := thumbnail(img, w, h)
	var b strings.Builder
	shades := []rune("·░▒▓█")
	for y := range h {
		if y > 0 {
			b.WriteByte('\n')
		}
		for x := range w {
			v := color.GrayModel.Convert(small.RGBAAt(x, y)).(color.Gray).Y
			b.WriteRune(shades[int(v)*len(shades)/256])
		}
	}
	f.add(&f.images, b.String())
}

type flight struct {
	cycle   int
	kind    int
	content string
}

type fragment struct {
	x    int
	text string
}

// Each lane carries one flight. Alternate directions and vary the drift
// so screenshots and snippets cross the field at different depths.
func (f *scanFeed) flights(w, h int, t float64) map[int]fragment {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.quotes)+len(f.images)+len(f.names) == 0 || h < 10 {
		return nil
	}
	result := map[int]fragment{}
	lanes := min(12, max(1, (h-3)/5))
	if f.active == nil {
		f.active = make(map[int]flight)
	}
	used := make(map[string]bool)
	for i := range lanes {
		pool := f.quotes
		style, kind := radium, 0
		if i%3 == 1 && len(f.images) > 0 {
			pool, style, kind = f.images, tank, 1
		} else if i%3 == 2 && len(f.names) > 0 {
			pool, style, kind = f.names, gold, 2
		}
		if len(pool) == 0 {
			if len(f.names) > 0 {
				pool, style, kind = f.names, gold, 2
			} else {
				pool, style, kind = f.images, tank, 1
			}
		}
		cycle := t/(5.2+.63*float64(i%4)) + .37*float64(i%2) + .16*float64(i/2)
		current, ok := f.active[i]
		if !ok || current.cycle != int(cycle) || current.kind != kind {
			current = flight{cycle: int(cycle), kind: kind}
			for offset := range len(pool) {
				candidate := pool[(int(cycle)+i+offset)%len(pool)]
				if !used[candidate] {
					current.content = candidate
					break
				}
			}
			if current.content != "" {
				f.active[i] = current
			}
		}
		if current.content == "" || used[current.content] {
			continue
		}
		used[current.content] = true
		parts := strings.Split(current.content, "\n")
		width := ansi.StringWidth(parts[0])
		progress := cycle - math.Floor(cycle)
		x := int(progress*float64(w+width)) - width
		if i%2 == 1 {
			x = w - width - x
		}
		y := 1 + i*5 + int((1-progress)*float64(5-len(parts)))
		if i == 0 && len(parts) == 1 {
			y = 1
		}
		if i == 2 && h >= 22 && h <= 27 && len(parts) == 1 {
			y = h - 3
		}
		for j, part := range parts {
			result[y+j] = fragment{x, style.Render(part)}
		}
	}
	return result
}

// Clip a flight to the open span so it disappears behind the foreground.
func (f fragment) paint(background string, x, width int) string {
	if f.text == "" {
		return background
	}
	left, right := max(x, f.x), min(x+width, f.x+ansi.StringWidth(f.text))
	if right-left < 4 {
		return background
	}
	text := ansi.Cut(f.text, left-f.x, right-f.x)
	if ansi.StringWidth(text) != right-left {
		return background
	}
	return ansi.Cut(background, 0, left-x) + text + ansi.Cut(background, right-x, width)
}
