package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// One decoder per visible animation. Its state moves between the update
// loop and the worker. Only immutable JPEG bytes reach the renderer.
type playback struct {
	wanted, active  *gifSource
	cancel          context.CancelFunc
	pending, failed bool
	next            *gifFrame
	strip           []picture
	original        *picture
}
type gifFrame struct {
	source *gifSource
	movie  *compositor
	index  int
	due    time.Time
	jpeg   []byte
}

func (src *gifSource) open(ctx context.Context) (*compositor, error) {
	raw := src.raw
	if len(raw) == 0 {
		db, err := cache()
		if err != nil {
			return nil, err
		}
		defer db.Close()
		err = db.QueryRowContext(ctx, "SELECT original FROM animations WHERE hash=?", src.key).Scan(&raw)
		if err != nil {
			return nil, err
		}
	}
	return decodeGIF(raw)
}

func (f gifFrame) advance(ctx context.Context) tea.Msg {
	if delay := time.Until(f.due); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return gifFrame{source: f.source}
		case <-timer.C:
		}
	}
	failed := gifFrame{source: f.source}
	if f.movie == nil {
		movie, err := f.source.open(ctx)
		if err != nil {
			return failed
		}
		f.movie = movie
		f.due = time.Now()
	}
	c := f.movie
	// Cap terminal traffic at 12 FPS. Composite skipped frames as well,
	// since later frames may depend on their pixels.
	deadline := time.Now().Add(time.Second / 12)
	for {
		if ctx.Err() != nil {
			return failed
		}
		canvas := c.compose(f.index)
		delay := time.Duration(c.Delay[f.index]) * 10 * time.Millisecond
		if delay < 20*time.Millisecond {
			delay = 100 * time.Millisecond
		}
		f.due = f.due.Add(delay)
		f.index = (f.index + 1) % len(c.Image)
		if f.due.After(deadline) || f.index == 0 {
			if f.due.Before(deadline) {
				f.due = deadline
			}
			w, h := canvas.Bounds().Dx(), canvas.Bounds().Dy()
			scale := max(w, h, 640)
			frame := thumbnail(canvas, max(1, w*640/scale), max(1, h*640/scale))
			var buf bytes.Buffer
			if jpeg.Encode(&buf, frame, &jpeg.Options{Quality: 85}) != nil {
				return failed
			}
			f.jpeg = buf.Bytes()
			return f
		}
	}
}

func (p *playback) receive(frame gifFrame) {
	p.pending = false
	if p.cancel == nil {
		return
	} // The view was closed while decoding.
	p.cancel()
	p.cancel = nil
	if p.active != frame.source {
		return
	}
	p.failed = frame.movie == nil
	p.next = &frame
	p.strip = nil
}

func (p *playback) stop() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.wanted = nil
	p.active = nil
	p.next = nil
	p.strip = nil
	p.original = nil
	p.failed = false
}

func (p *playback) schedule() tea.Cmd {
	if p.wanted != p.active {
		src := p.wanted
		p.stop()
		p.active = src
	}
	if p.active == nil || p.pending || p.failed {
		return nil
	}
	f := gifFrame{source: p.active}
	if p.next != nil {
		f = *p.next
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.pending = true
	return func() tea.Msg { return f.advance(ctx) }
}

func (p *playback) visible(pics []picture) []picture {
	for i, pic := range pics {
		if pic.clip == nil {
			continue
		}
		p.wanted = pic.clip
		if pic.clip != p.active || p.next == nil || p.failed {
			return pics
		}
		if p.original != &pics[0] || len(p.strip) != len(pics) {
			p.original = &pics[0]
			p.strip = slices.Clone(pics)
			p.strip[i].Data = p.next.jpeg
		}
		return p.strip
	}
	return pics
}
