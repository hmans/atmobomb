package main

import "math"

const titleWord = "ATOMBOMB"
const titleWidth = len(titleWord)*6 - 1

func marquee(width, height int, seconds float64, finale bool) []string {
	pixels := make([]blastPixel, width*height)
	put := func(x, y int, c rune, color int) {
		if x >= 0 && x < width && y >= 0 && y < height {
			pixels[y*width+x] = blastPixel{c, color}
		}
	}
	age := seconds - windup
	word := titleWord
	if finale && age > .43 {
		word = "KABOOM!!"
	}
	left, cy := (width-(len(word)*6-1))/2, height/2
	fuse := left + titleWidth/2
	// The center of the title emits a pair of pulses every 1.65 seconds.
	cycle := math.Mod(seconds, 1.65)
	front := cycle * 43
	if seconds > 0 {
		if !finale {
			titleSparks(width, height, fuse, seconds, put)
		}
		// Two comets wrap around the sign, leaving incandescent tails.
		for i := range 2 {
			for j := 18; j >= 0; j-- {
				t := seconds*3.1 + float64(i)*math.Pi - float64(j)*.043
				sy, sx := math.Sincos(t)
				x := int(math.Round(float64(width-1) * (.5 + .48*sx)))
				y := cy + int(math.Round(float64(cy)*sy))
				glyph, color := '·', 7
				if j < 12 {
					glyph, color = '∘', 3
				}
				if j < 6 {
					glyph, color = '•', 4
				}
				if j == 0 {
					glyph, color = '✹', 6
				}
				put(x, y, glyph, color)
			}
		}
	}

	// Paint the glyphs last so even a direct hit leaves the name legible.
	for i, ch := range word {
		x0 := left + 6*i
		distance := math.Abs(float64(x0 + 2 - fuse))
		delay := cycle - distance/43
		lift := 0
		if seconds > 0 {
			bounce := .53 * math.Sin(seconds*4.2+float64(i)*.83)
			if delay >= 0 {
				bounce += float64(cy-1) * math.Sin(delay*14) * math.Exp(-delay*4)
			}
			lift = min(cy-2, max(2-cy, int(math.Round(bounce))))
		}
		for y, bits := range glyphs[ch] {
			for x := range 5 {
				if bits&(16>>x) == 0 {
					continue
				}
				px, py := x0+x, cy-2+y-lift
				brick := '█'
				color := 5
				if y < 2 {
					color = 1
				}
				if seconds > 0 && math.Abs(math.Abs(float64(px-fuse))-front) < 3 {
					color = 6
				}
				if finale && age >= 0 && age <= .43 {
					seed := float64(31*i + 5*y + x)
					px += int(age * (65*math.Cos(seed) + float64(px-width/2)*2))
					py += int(age*(24*math.Sin(seed)-12) + age*age*48)
					brick = []rune("▓▒░✦")[int(seed)%4]
				}
				put(px, py, brick, color)
			}
		}
	}
	return renderPixels(pixels, width, sparkColors)
}

func titleSparks(width, height, fuse int, seconds float64, put func(int, int, rune, int)) {
	cy := height / 2
	// Hot fragments spray out of the fuse. Gravity brings the long arcs
	// back down behind the letters. Stagger respawns between full volleys.
	for i := range 112 {
		seed := float64(i)
		t := math.Mod(seconds+float64(i%4)*.4125, 1.65)
		vx := 23 + 49*math.Abs(math.Sin(seed*17))
		if (i/4)%2 == 0 {
			vx *= -1
		}
		vy := float64(cy) * (-5.4 + 6.6*math.Cos(seed*2.4))
		for tail := 1; tail >= 0; tail-- {
			u := t - float64(tail)*.025
			if u < 0 {
				continue
			}
			x := fuse + int(math.Round(vx*u))
			y := cy + int(math.Round(u*(vy+float64(cy)*4.5*u)))
			glyph, color := '·', 7
			if tail == 0 {
				glyph = []rune("✦+·∘✧")[i%5]
				color = 1 + i%5
				if u < .12 {
					color = 6
				}
			}
			put(x, y, glyph, color)
		}
	}
	// Jagged side discharges chase each wave out to the terminal edges.
	for _, dir := range []int{-1, 1} {
		t := math.Mod(seconds, 1.65)
		if dir > 0 {
			t -= .53
		}
		if t < 0 || t > .49 {
			continue
		}
		for j := range (width - titleWidth) / 2 {
			x := j
			if dir > 0 {
				x = width - 1 - j
			}
			phase := float64(j)*1.47 + math.Floor(t*9)
			y := cy + int(math.Round(math.Sin(phase)*1.25))
			glyph := '╱'
			if math.Cos(phase)*float64(dir) > 0 {
				glyph = '╲'
			}
			color := 2
			if j%4 == 0 {
				glyph, color = '✧', 6
			}
			put(x, y, glyph, color)
		}
	}
}
