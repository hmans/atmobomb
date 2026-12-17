package main

import (
	"math"
	"math/rand/v2"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var falloutColors = []lipgloss.Style{
	lipgloss.NewStyle().Foreground(lipgloss.Color("#235346")),
	tank, lipgloss.NewStyle().Foreground(lipgloss.Color("#32B475")),
	radium, uranium, mint, phosphor[6],
}

// Replay the same seeds every frame. Positions depend on elapsed time, so
// slow terminals skip frames without changing the speed of the particles.
func fallout(w, h int, t, density float64) []blastPixel {
	field := make([]blastPixel, w*h)
	rng := rand.New(rand.NewPCG(0x235, 0x239))
	put := func(x, y int, g rune, heat int) {
		if x >= 0 && x < w && y >= 0 && y < h && heat >= field[y*w+x].heat {
			field[y*w+x] = blastPixel{g, heat}
		}
	}
	// Three depths of rising debris. A travelling crosswind bends the trails.
	for i := range int(float64(w*h) * density / 9) {
		depth := rng.Float64()
		x0, y0 := rng.Float64()*float64(w), rng.Float64()*float64(h+8)
		phase := rng.Float64() * 2 * math.Pi
		speed := 1.6 + depth*depth*13
		y := float64(h+4) - math.Mod(y0+t*speed, float64(h+8))
		x := x0 + 3*math.Sin(.17*y+phase+1.4*t) + 5*math.Sin(y*.1-t*.85)
		ix, iy := int(math.Round(x)), int(math.Round(y))
		switch {
		case depth < .68:
			put(ix, iy, []rune("⠁⢀⠂⠈·")[i%5], i%2)
		case depth < .93:
			put(ix, iy, []rune("∘·◦•")[i%4], 2)
		default:
			put(ix, iy+2, '⠂', 0)
			put(ix, iy+1, '·', 2)
			put(ix, iy, []rune("✧∘✦+")[i%4], 3+i%2)
		}
	}
	// Expanding rings break into twisting spokes in sync with the marquee.
	radius := math.Hypot(float64(w)/2, float64(h))
	// Keep each spoke on its original path as more particles join it.
	rng = rand.New(rand.NewPCG(0x235, 0x240))
	for i := range int(float64(w+h) * 2 * density) {
		angle := rng.Float64() * 2 * math.Pi
		age := math.Mod(t+1.65-rng.Float64()*.35, 1.65) / 1.65
		distance := radius * (.07 + age*(.65+.65*rng.Float64()))
		angle += .48*age + .09*math.Sin(angle*9+t*2)
		dy, dx := math.Sincos(angle)
		for j := range 3 {
			r := distance - float64(j)*1.6
			x, y := int(float64(w)*.5+dx*r), int(float64(h)*.5+dy*r*.5)
			if j == 0 && i%5 == 0 {
				put(x, y, []rune("✦✧+•")[i%4], 3+i%4)
			} else {
				put(x, y, '·', 2-j)
			}
		}
	}
	// Short forks of plasma race along the two edges between pulses.
	for side := range 2 {
		phase := math.Mod(t+.83*float64(side), 1.65)
		if phase > .57*min(1, density) {
			continue
		}
		spark := rand.New(rand.NewPCG(uint64(t*9), uint64(side+1)))
		x := min(5, w/12)
		head := int(phase * float64(h) * 2.5)
		for y := range h {
			next := max(0, min(w/8, x+spark.IntN(5)-2))
			dx := next - x
			for i := range max(1, max(dx, -dx)) {
				px, py := x+i, y
				slope := '╲'
				if dx < 0 {
					px = x - i
					slope = '╱'
				}
				if dx == 0 {
					slope = '│'
				}
				if side == 1 {
					px, py = w-1-px, h-1-py
				}
				age := head - y
				if age >= 0 && age < h/2 {
					heat := max(1, 5-age*10/h)
					if age == 0 {
						slope = '✦'
						heat = 6
					}
					put(px, py, slope, heat)
					if i == 0 && spark.IntN(3) == 0 {
						put(px+spark.IntN(9)-4, py, '✧', 3)
					}
				}
			}
			x = next
		}
	}
	return field
}

// Accelerate smoothly into a spiral of hot sparks around the digits.
func countdownFallout(w, h int, seconds float64) []blastPixel {
	u := min(1, max(0, seconds/3))
	charge := u * u
	t := seconds * (.45 + charge)
	field := fallout(w, h, t, .12+charge*2.35)
	rng := rand.New(rand.NewPCG(0x235, 0x241))
	radius := math.Hypot(float64(w)/2, float64(h))
	for i := range int(float64(w*h) * charge / 36) {
		age := math.Mod(rng.Float64()+t*.53, 1)
		angle := rng.Float64()*math.Pi*2 + age*1.35
		for j := range 4 {
			d := float64(j) * .018
			dy, dx := math.Sincos(angle - d*1.35)
			r := radius * (1 - age + d)
			x, y := int(float64(w)/2+dx*r), int(float64(h)/2+dy*r*.5)
			if x < 0 || x >= w || y < 0 || y >= h {
				continue
			}
			heat := int(3*charge) + 3 - j
			glyph := []rune("✦•∘·")[j]
			if j == 0 && i%3 != 0 {
				glyph = '✧'
			}
			field[y*w+x] = blastPixel{glyph, heat}
		}
	}
	return field
}

var ignitionColors = []lipgloss.Style{
	lipgloss.NewStyle().Foreground(lipgloss.Color("#57352B")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#714132")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#92513D")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#B76349")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#D57051")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#EF7E59")),
	accent,
}

// Paint only open space. Keep a quiet margin around the controls, the atom,
// and the text even when the terminal is narrower than the normal layout.
func (a *application) particleScreen(rows []string, seconds float64) tea.View {
	view := a.screen(rows)
	if a.still || a.w < 20 || a.h < 6 {
		return view
	}
	var field []blastPixel
	lines := strings.Split(view.Content, "\n")
	var flights map[int]fragment
	palette := falloutColors
	switch a.phase {
	case scanning:
		field = fallout(a.w, a.h, seconds, 1)
		flights = a.feed.flights(a.w, lines, seconds)
	case countdown, writing:
		if a.phase == writing {
			seconds += a.started.Sub(a.countdownStart).Seconds()
		}
		field = countdownFallout(a.w, a.h, seconds)
		palette = ignitionColors
	case complete:
		// Launch the exact field present at ignition. Reconstructing it also
		// keeps trajectories deterministic across redraws and resizes.
		atIgnition := countdownFallout(a.w, a.h, a.burst.Sub(a.countdownStart).Seconds())
		field = blastDebris(atIgnition, a.w, a.h, seconds)
		palette = ignitionColors
	default:
		return view
	}
	for y, line := range lines {
		line += strings.Repeat(" ", max(0, a.w-ansi.StringWidth(line)))
		var out strings.Builder
		last := 0
		for i := 0; i < len(line); {
			if line[i] != ' ' {
				i++
				continue
			}
			start := i
			for i < len(line) && line[i] == ' ' {
				i++
			}
			end := i
			margin := 3
			if a.phase == complete && y >= 2 {
				margin = 1
			}
			if start > 0 {
				start += margin
			}
			if end < len(line) {
				end -= margin
			}
			// Leave the negative space inside the countdown digits clear.
			if a.phase == countdown && start > 0 && end < len(line) {
				continue
			}
			if end-start < 3 {
				continue
			}
			x := ansi.StringWidth(line[:start])
			offset := y*a.w + x
			out.WriteString(line[last:start])
			background := renderPixels(field[offset:offset+end-start], end-start, palette)[0]
			out.WriteString(flights[y].paint(background, x, end-start))
			last = end
		}
		out.WriteString(line[last:])
		lines[y] = out.String()
	}
	view.Content = strings.Join(lines, "\n")
	return view
}

// The pressure front lifts the debris radially. Air resistance slows the
// horizontal motion while gravity pulls even the upward sparks back down.
func blastDebris(source []blastPixel, w, h int, age float64) []blastPixel {
	if age <= 0 {
		return source
	}
	field := make([]blastPixel, len(source))
	size := math.Hypot(float64(w)/2, float64(h))
	rng := rand.New(rand.NewPCG(0x235, 0x243))
	for i, p := range source {
		if p.glyph == 0 {
			continue
		}
		x, y := float64(i%w), float64(i/w)
		dx, dy := x-float64(w)/2, 2*y-float64(h)
		distance := math.Hypot(dx, dy)
		t := age - .36*distance/size
		speed := .32 + 1.4*rng.Float64()
		lift := .2 + .65*rng.Float64()
		gravity := .34 + .67*rng.Float64()
		if t <= 0 {
			if field[i].glyph == 0 {
				field[i] = p
			}
			continue
		}
		vx := float64(w) * .52 * speed * dx / max(1, distance)
		vy := float64(h) * (speed*dy/max(1, distance) - lift)
		// Trace the recent path of hot fragments, shortening it as they cool.
		heat := max(1, min(6, p.heat+3)-int(2*t))
		for j := min(3, heat-1); j >= 0; j-- {
			u := t - .028*float64(j)
			if u < 0 {
				continue
			}
			drift := 1 - math.Exp(-2.7*u)
			px := int(math.Round(x + vx*drift/2.7 + drift*math.Sin(5*u+x)))
			py := int(math.Round(y + vy*drift/2.7 + float64(h)*gravity*u*u*.62))
			if px < 0 || px >= w || py < 0 || py >= h {
				continue
			}
			glyph := '·'
			if j == 0 {
				glyph = []rune("··∘•+✧✦")[heat]
			}
			cell := &field[py*w+px]
			if heat-j >= cell.heat {
				*cell = blastPixel{glyph, heat - j}
			}
		}
	}
	return field
}
