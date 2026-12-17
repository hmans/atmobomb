package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"math"
)

// The offline sample exercises the same compositor and player as downloads.
func demoGIF() picture {
	palette := color.Palette{color.RGBA{27, 20, 48, 255}, color.RGBA{255, 192, 60, 255}, color.RGBA{50, 20, 55, 255}, color.RGBA{115, 250, 211, 255}}
	var loop gif.GIF
	for i := range 24 {
		frame := image.NewPaletted(image.Rect(0, 0, 180, 120), palette)
		phase := float64(i) * math.Pi / 12
		shift := int(12 * math.Sin(phase))
		for y := range 120 {
			for x := range 180 {
				dx, dy := x-90-shift, y-60+int(9*math.Cos(phase*2))
				r := dx*dx + dy*dy
				if r >= 49*49 {
					continue
				}
				col := uint8(1)
				ex, ey := int(math.Abs(float64(dx)))-18, dy+12
				if ex*ex+ey*ey < 100 {
					col = 2
					if (ex-shift/3)*(ex-shift/3)+ey*ey < 20 {
						col = 3
					}
				}
				if i >= 15 && i <= 17 && ey*ey < 100 && ex*ex < 100 {
					col = 1
					if ey*ey < 5 {
						col = 2
					}
				}
				if dy > 9 && r < 27*27 {
					col = 2
				}
				frame.SetColorIndex(x, y, col)
			}
		}
		loop.Image = append(loop.Image, frame)
		loop.Delay = append(loop.Delay, 10)
	}
	var buf bytes.Buffer
	_ = gif.EncodeAll(&buf, &loop)
	movie, err := decodeGIF(buf.Bytes())
	if err != nil {
		return demoPicture()
	}
	data, _ := movie.storyboard(context.Background(), 540)
	return picture{Data: data, clip: &gifSource{raw: buf.Bytes()}, Group: "name:smileyface", Meme: memeLabel{"Smiley Face", "A bouncing smiley looks around and blinks."}, Class: imageClass{"Reaction", .92}}
}
