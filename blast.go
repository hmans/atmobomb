package main

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

var blastColors = [...]lipgloss.Style{
	muted,
	lipgloss.NewStyle().Foreground(lipgloss.Color("#B355B5")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#FF426A")),
	accent, gold, phosphor[6], mint, focus,
}

// The title breaks apart above the blast. Keep the receipt and controls
// outside the blast area, even when the terminal shrinks mid-frame.
func blastRows(w, h int, age, spring float64) []string {
	if h <= 0 {
		return nil
	}
	var rows []string
	if w >= titleWidth && h >= 19 {
		rows = marquee(w, 7, age, true)
		h -= len(rows)
	}
	if age < windup {
		core := orbitFrame(age, age/windup)
		for y := range h {
			i := y - h/2 + len(core)/2
			line := ""
			if i >= 0 && i < len(core) {
				line = strings.Repeat(" ", max(0, (w-25)/2)) + core[i]
			}
			rows = append(rows, line)
		}
		return rows
	}
	return append(rows, fireball(w, h, age-windup, spring)...)
}

type blastPixel struct {
	glyph rune
	heat  int
}

func fireball(w, h int, t, spring float64) []string {
	pixels := make([]blastPixel, w*h)
	put := func(x, y int, c rune, heat int) {
		if x >= 0 && x < w && y >= 0 && y < h {
			pixels[y*w+x] = blastPixel{c, heat}
		}
	}
	// A short, damped camera kick. The shock front outruns the ejecta.
	kick := math.Exp(-6 * t)
	cx := float64(w-1)/2 + math.Round(3*kick*math.Sin(71*t))
	cy := float64(h-1)*.52 + math.Round(1.6*kick*math.Sin(55*t))
	size := min(float64(w)*.5, float64(h)*1.6)
	for y := range h {
		for x := range w {
			dx, dy := float64(x)-cx, 2*(float64(y)-cy)
			distance := math.Hypot(dx, dy)
			front := distance - t*size*3.4
			switch {
			case math.Abs(front) < .8:
				put(x, y, '█', 5)
			case front < 0 && front > -3:
				put(x, y, '░', 2)
			case math.Abs(front+size*.38) < .65:
				put(x, y, '✧', 6)
			}
		}
	}
	// Fixed launch angles keep the trajectories continuous across frames.
	for i := range 96 {
		seed := float64(i)
		sy, sx := math.Sincos(seed * 2.39996)
		speed := size * (.9 + .65*math.Sin(seed*17) + float64(i%5)*.49)
		for j := 4; j >= 0; j-- {
			u := t - float64(j)*.016
			if u < 0 {
				continue
			}
			x := cx + sx*speed*u
			y := cy + .5*(sy*speed*u+size*u*(1.55*u-.5))
			glyph := '·'
			heat := max(1, 5-j)
			if j == 0 {
				glyph = []rune("✦+✶◆")[i%4]
			}
			put(int(math.Round(x)), int(math.Round(y)), glyph, heat)
		}
	}

	// Lift a boiling cap off the fireball. The spring overshoots its final
	// width while hot gas rises through the stem and dust rolls out below.
	rise := 1 - math.Exp(-3.8*t)
	top := cy*(1-rise) + float64(h)*.27*rise
	floor := cy + (float64(h-1)-cy)*rise
	radius := max(1, size*(.09+.67*spring))
	// Forks run from the cap to the ground behind the cloud. Hold each
	// bolt for several frames so it reads as a single discharge.
	for side, sign := range []float64{-1, 1} {
		phase := t - .48 - float64(side)*.09
		if phase < 0 || math.Mod(phase, .42) > .26 {
			continue
		}
		seed := math.Floor(phase/.42)*7 + float64(side)
		x := int(cx + sign*radius*.82)
		for y := int(top); y < int(floor); y++ {
			step := int(math.Round(1.4 + 3.1*math.Sin(float64(y)*2.1+seed)))
			end := x + int(sign)*step
			for col := min(x, end) + 1; col < max(x, end); col++ {
				put(col, y, '─', 6)
			}
			glyph := '│'
			if end > x {
				glyph = '╲'
			} else if end < x {
				glyph = '╱'
			}
			put(x, y, glyph, 5)
			x = end
		}
		put(x, int(floor)-1, '✷', 5)
	}
	for y := range h {
		for x := range w {
			dx := float64(x) - cx
			u := dx / radius
			v := (float64(y) - top) / max(1, float64(h)*(.06+.19*spring))
			noise := .09*math.Sin(17*u+5*t) + .06*math.Cos(9*u-8*t+3*v)
			cap := 1 - u*u - v*v + noise
			z := (float64(y) - top) / max(1, floor-top)
			stem := .14 + 1.25*(z-.55)*(z-.55) - math.Abs(u+.045*math.Sin(10*z+6*t))
			dust := 1 - math.Pow(u/(.5+rise), 2) - math.Pow((float64(y)-floor)/max(1, .12*float64(h)), 2) + noise
			heat := 0.
			switch {
			case cap > 0:
				heat = cap + .17*math.Sin(12*u+4*v-7*t) + .12*math.Cos(7*v+9*t)
			case z > .1 && dust > 0:
				heat = dust*.54 + noise
			case z > 0 && z <= 1 && stem > 0:
				heat = stem*3 + .18*math.Sin(14*z+10*t)
			default:
				continue
			}
			level := min(5, max(0, int(1+4*heat+4*kick)))
			put(x, y, []rune("░▒▓███")[level], level)
		}
	}
	if t > .35 && radius > 8 && h >= 9 {
		face := "╲◉ Д ◉╱"
		if t > .63 {
			face = "◥● ∇ ●◤"
		}
		for i, c := range []rune(face) {
			put(int(cx)-3+i, int(math.Round(top)), c, 7)
		}
	}
	return renderPixels(pixels, w, blastColors[:])
}

// Render runs of equal color together to limit terminal traffic.
func renderPixels(pixels []blastPixel, w int, palette []lipgloss.Style) []string {
	h := len(pixels) / w
	rows := make([]string, h)
	for y := range rows {
		var line strings.Builder
		row := pixels[y*w : (y+1)*w]
		for i := 0; i < w; {
			p := row[i]
			if p.glyph == 0 {
				line.WriteByte(' ')
				i++
				continue
			}
			var run strings.Builder
			for i < w && row[i].glyph != 0 && row[i].heat == p.heat {
				run.WriteRune(row[i].glyph)
				i++
			}
			line.WriteString(palette[p.heat].Render(run.String()))
		}
		rows[y] = line.String()
	}
	return rows
}
