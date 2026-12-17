package main

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

// Each terminal cell contains a 2×4 Braille raster. Coordinates below are
// in dots, with the origin at the centre of the reactor.
type particleCell struct {
	dots  rune
	light int
}
type reactor [11][25]particleCell

var phosphor = []lipgloss.Style{
	muted,
	lipgloss.NewStyle().Foreground(lipgloss.Color("#427B85")),
	lipgloss.NewStyle().Foreground(lipgloss.Color("#399EAA")),
	mint,
	gold,
	accent,
	lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFF6DF")),
}

func (r *reactor) plot(x, y float64, light int) {
	ix, iy := int(math.Round(24.5+x)), int(math.Round(21.5+y))
	if ix < 0 || ix >= 50 || iy < 0 || iy >= 44 {
		return
	}
	mask := [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	cell := &r[iy/4][ix/2]
	cell.dots |= mask[iy%4][ix%2]
	cell.light = max(cell.light, light)
}

func (r *reactor) particle(x, y, radius float64, light int) {
	for i := -2; i <= 2; i++ {
		for j := -2; j <= 2; j++ {
			if float64(i*i+j*j) <= radius*radius {
				r.plot(x+float64(i), y+float64(j), light)
			}
		}
	}
}

const windup = .34

func orbitFrame(seconds, charge float64) []string {
	var r reactor
	// A slow precession keeps the three orbital planes readable. During
	// ignition they speed up and collapse into the nucleus.
	spin := charge * charge
	scale := 1 - .84*spin
	for i := range 3 {
		index := float64(i)
		angle := index*math.Pi/3 + seconds*.18 + spin*1.6
		sin, cos := math.Sincos(angle)
		phase := seconds*(2.45+.31*index) + index*2.35 + spin*4.8
		tilt := 7.4 + 1.15*math.Sin(seconds*.9+index*2)
		project := func(t float64) (float64, float64) {
			sy, cx := math.Sincos(t)
			x, y := scale*19.4*cx, scale*tilt*sy
			return x*cos - y*sin, x*sin + y*cos
		}
		for k := range 180 {
			t := float64(k) * math.Pi / 90
			x, y := project(t)
			light := 1
			if k < 90 {
				light = 2
			}
			r.plot(x, y, light)
		}
		for k := 40; k >= 0; k-- {
			x, y := project(phase - float64(k)*.028)
			light := 3
			if k < 19 {
				light = 4
			}
			if k < 8 {
				light = 5
			}
			if k == 0 {
				r.particle(x, y, 1.8, 6)
			} else if k < 12 {
				r.particle(x, y, 1, light)
			} else {
				r.plot(x, y, light)
			}
		}
	}
	// Counter-rotating arcs surround a blinking core.
	for k := range 96 {
		if k%24 > 16 {
			continue
		}
		t := float64(k)*math.Pi/48 - seconds*1.4
		radius := 6.2 + .55*math.Sin(5*seconds) + charge
		r.plot(radius*math.Cos(t), radius*math.Sin(t), 5)
	}
	face := "◉ᴗ◉"
	if math.Mod(seconds, 3.8) > 3.64 {
		face = "−ᴗ−"
	}
	if charge > 0 {
		face = "●o●"
	}
	if charge > .55 {
		face = ">o<"
	}
	rows := make([]string, len(r))
	for y, row := range r {
		var line strings.Builder
		for x, c := range row {
			switch {
			case y == 5 && x == 11:
				line.WriteString(gold.Bold(true).Render(face))
			case y == 5 && x >= 12 && x <= 13:
				continue
			case c.dots == 0:
				line.WriteByte(' ')
			default:
				line.WriteString(phosphor[c.light].Render(string(0x2800 + c.dots)))
			}
		}
		rows[y] = line.String()
	}
	return rows
}
