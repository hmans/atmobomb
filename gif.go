package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

const (
	maxGIFBytes    = 5 << 20
	maxGIFPixels   = 2_000_000
	maxGIFWork     = 48_000_000
	maxGIFFrames   = 240
	storyboardHint = "This image is one animated GIF. Read the six frames in time order, left to right across the top row, then the bottom row. Consider changes in actions, gestures and text."
)

// Keep the original in SQLite. A review only needs its storyboard until
// the user opens a preview. With disk caching off, retain bounded bytes.
type gifSource struct {
	key []byte
	raw []byte
}

func gifURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !strings.HasSuffix(strings.ToLower(u.Path), ".gif") {
		return ""
	}
	switch strings.ToLower(u.Host) {
	case "static.klipy.com", "media.tenor.com", "media1.tenor.com", "c.tenor.com":
	default:
		return ""
	}
	// Bluesky appends dimensions and alternate video URLs to the GIF.
	q := u.Query()
	for _, k := range []string{"hh", "ww", "mp4", "webm"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String()
}

func fetchGIF(ctx context.Context, src string) ([]byte, error) {
	if src == "" || gifURL(src) != src {
		return nil, errors.New("unsupported GIF URL")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxGIFBytes {
		return nil, errors.New("GIF unavailable or too large")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxGIFBytes+1))
	if err != nil || len(data) > maxGIFBytes {
		return nil, errors.New("cannot read GIF")
	}
	return data, nil
}

// DecodeAll allocates every frame. Walk the block boundaries first so a
// tiny compressed file cannot request unbounded canvases or frame counts.
func validGIF(data []byte) bool {
	if len(data) < 13 || len(data) > maxGIFBytes {
		return false
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > maxGIFPixels {
		return false
	}
	tableSize := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (1 + (flags & 7))
	}
	pixels := cfg.Width * cfg.Height
	frames := 0
	for i := 13 + tableSize(data[10]); i < len(data); {
		switch data[i] {
		case 0x3b:
			return frames > 1
		case 0x21:
			i += 2 // extension marker and label
		case 0x2c:
			if i+10 > len(data) {
				return false
			}
			frames++
			if frames > maxGIFFrames || pixels*frames > maxGIFWork {
				return false
			}
			// Check the subrectangle before the decoder allocates its palette indices.
			size := func(offset int) int { return int(binary.LittleEndian.Uint16(data[i+offset:])) }
			if size(5) == 0 || size(7) == 0 || size(1)+size(5) > cfg.Width || size(3)+size(7) > cfg.Height {
				return false
			}
			i += 11 + tableSize(data[i+9]) // descriptor, optional palette, LZW code size
		default:
			return false
		}
		for {
			if i >= len(data) {
				return false
			}
			n := int(data[i])
			i += n + 1
			if n == 0 {
				break
			}
		}
	}
	return false
}

type compositor struct {
	*gif.GIF
	canvas, previous *image.RGBA
}

func decodeGIF(data []byte) (*compositor, error) {
	if !validGIF(data) {
		return nil, errors.New("invalid or oversized animation")
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return &compositor{GIF: g, canvas: image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))}, nil
}

// GIFs can encode only the changed rectangle. Dispose the previous image
// before drawing the next one, including transparent overlays.
func (c *compositor) compose(i int) *image.RGBA {
	if i == 0 {
		clear(c.canvas.Pix)
	} else {
		b := c.Image[i-1].Bounds()
		switch c.Disposal[i-1] {
		case gif.DisposalBackground:
			draw.Draw(c.canvas, b, image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			draw.Draw(c.canvas, b, c.previous, b.Min, draw.Src)
		}
	}
	src := c.Image[i]
	if c.Disposal[i] == gif.DisposalPrevious {
		if c.previous == nil {
			c.previous = image.NewRGBA(c.canvas.Bounds())
		}
		draw.Draw(c.previous, src.Bounds(), c.canvas, src.Bounds().Min, draw.Src)
	}
	draw.Draw(c.canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
	return c.canvas
}

func (c *compositor) storyboard(ctx context.Context, limit int) ([]byte, error) {
	w, h := c.Config.Width, c.Config.Height
	scale := max(3*w, 2*h, limit)
	tw, th := max(1, w*limit/scale), max(1, h*limit/scale)
	sheet := image.NewRGBA(image.Rect(0, 0, 3*tw, 2*th))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	// Include the first and last frame even if one of them is very brief.
	slot := 0
	for i := range c.Image {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		frame := c.compose(i)
		for slot < 6 && (slot*(len(c.Image)-1)+2)/5 == i {
			dest := image.Rect(0, 0, tw, th).Add(image.Pt(slot%3*tw, slot/3*th))
			draw.ApproxBiLinear.Scale(sheet, dest, frame, frame.Bounds(), draw.Over, nil)
			slot++
		}
	}
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, sheet, &jpeg.Options{Quality: 85})
	return buf.Bytes(), err
}

func (l *imageLoader) loadGIF(ctx context.Context, pic *picture) error {
	hash := sha256.Sum256([]byte(fmt.Sprintf("gif-v1:%d:%s", l.opt.MaxDimension, pic.animationURL)))
	key := hash[:]
	if l.opt.Cache {
		err := l.db.QueryRowContext(ctx, "SELECT data FROM pictures JOIN animations USING(hash) WHERE hash=?", key).Scan(&pic.Data)
		if err == nil {
			pic.clip = &gifSource{key: key}
			return pic.fingerprint()
		}
		if err != sql.ErrNoRows {
			return err
		}
	}
	if l.offline {
		return sql.ErrNoRows
	}
	raw, err := fetchGIF(ctx, pic.animationURL)
	if err != nil {
		return err
	}
	if !l.opt.Cache && l.retained+len(raw) > 64<<20 {
		return errors.New("animation memory limit")
	}
	movie, err := decodeGIF(raw)
	if err != nil {
		return err
	}
	sheet, err := movie.storyboard(ctx, l.opt.MaxDimension)
	if err != nil {
		return err
	}
	pic.Data = sheet
	if err = pic.fingerprint(); err != nil {
		return err
	}
	if !l.opt.Cache {
		l.retained += len(raw)
		pic.clip = &gifSource{raw: raw}
		return nil
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO pictures VALUES(?,?,unixepoch())", key, sheet); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO animations(hash,original) VALUES(?,?)", key, raw); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	pic.clip = &gifSource{key: key}
	return nil
}
