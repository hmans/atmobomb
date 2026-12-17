package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestGIFComposition(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	base := image.NewPaletted(image.Rect(0, 0, 8, 4), pal)
	patch := image.NewPaletted(image.Rect(1, 1, 3, 3), pal)
	for i := range patch.Pix {
		patch.Pix[i] = 1
	}
	other := image.NewPaletted(image.Rect(4, 1, 6, 3), pal)
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{base, patch, other, patch}, Delay: []int{1, 1, 1, 1}, Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground, gif.DisposalNone}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := decodeGIF(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	c.compose(0)
	if c.compose(1).RGBAAt(1, 1).R != 255 || c.compose(2).RGBAAt(1, 1).R != 0 || c.compose(3).RGBAAt(4, 1).A != 0 {
		t.Fatal("incorrect partial-frame disposal")
	}
	if validGIF(buf.Bytes()[:buf.Len()-1]) {
		t.Fatal("truncated GIF")
	}
	binary.LittleEndian.PutUint16(buf.Bytes()[6:], 65535)
	binary.LittleEndian.PutUint16(buf.Bytes()[8:], 65535)
	if validGIF(buf.Bytes()) {
		t.Fatal("unbounded canvas")
	}
}

func TestGIFStoryboardAndCache(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, t.TempDir())
	}
	db, err := cache()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	libraryDB := testDB(t)
	ctx := t.Context()
	p, _ := embeddedPolicy()
	p.Images.MaxDimension = 300
	fixture := demoGIF()
	raw := fixture.clip.raw
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		if r.URL.String() != "https://static.klipy.com/test.gif" {
			t.Fatal("unexpected download", r.URL)
		}
		calls++
		return response(200, string(raw))
	})
	var embed postEmbed
	embed.External = &struct{ URI, Thumb string }{"https://static.klipy.com/test.gif?hh=2&ww=4&mp4=foo", "https://cdn.bsky.app/preview"}
	for _, offline := range []bool{false, true} {
		loader, err := p.newImageLoader(ctx, db, libraryDB, nil)
		if err != nil {
			t.Fatal(err)
		}
		loader.offline = offline
		sample := thread{Replies: []reply{{Pictures: embed.pictures()}, {Pictures: embed.pictures()}}}
		if err = loader.finish(ctx, &sample, nil); err != nil {
			t.Fatal(err)
		}
		pic := sample.Replies[0].Pictures[0]
		if calls != 1 || pic.clip == nil || pic.clip != sample.Replies[1].Pictures[0].clip {
			t.Fatal("failed to reuse animation", calls)
		}
		sheet, err := jpeg.Decode(bytes.NewReader(pic.Data))
		if err != nil || sheet.Bounds() != image.Rect(0, 0, 300, 132) {
			t.Fatal("sheet size", err)
		}
		groups := p.Images.cluster(ctx, &sample)
		if len(groups) != 1 || groups[0].digest != fmt.Sprintf("%x", sha256.Sum256(pic.Data)) {
			t.Fatal("not grouped by storyboard")
		}
		if _, err = libraryDB.Exec("INSERT OR REPLACE INTO meme_labels VALUES(?,0,'Bounce','Movement')", groups[0].digest); err != nil {
			t.Fatal(err)
		}
		rows, keys, err := savedMemes(ctx, libraryDB, db, p)
		if err != nil {
			t.Fatal(err)
		}
		m := newDesk(ctx, options{dryRun: true, graphics: "blocks"}, p)
		m.gallery.keys = keys
		m.showMemes(rows, nil)
		if len(m.gallery.pics) != 1 || m.gallery.pics[0].clip == nil {
			t.Fatal("lost cached animation")
		}
		movie, err := m.gallery.pics[0].clip.open(ctx)
		if err != nil || len(movie.Image) != 24 {
			t.Fatal("original not cached", err)
		}
	}
}

func TestGIFFallback(t *testing.T) {
	for _, bad := range []string{"https://static.klipy.com.invalid/x.gif", "http://media.tenor.com/x.gif", "https://user@media.tenor.com/x.gif", "https://media.tenor.com:8443/x.gif", "https://example.net/x.gif", "https://media.tenor.com/x.html"} {
		if gifURL(bad) != "" {
			t.Fatal("allowed", bad)
		}
	}
	db := testDB(t)
	p, _ := embeddedPolicy()
	p.Images.Cache = false
	pic := demoPicture()
	mock(t, func(r *http.Request) *http.Response {
		switch r.URL.Host {
		case "media.tenor.com":
			return response(200, "bad gif")
		case "cdn.bsky.app":
			return response(200, string(pic.Data))
		default:
			t.Fatal(r.URL)
			return nil
		}
	})
	loader, err := p.newImageLoader(t.Context(), db, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := picture{animationURL: "https://media.tenor.com/x.gif", URL: "https://cdn.bsky.app/thumb"}
	loader.load(t.Context(), &target)
	if target.clip != nil || len(target.Data) == 0 {
		t.Fatal("missing fallback")
	}
}

func TestGIFPlayback(t *testing.T) {
	m := newDesk(t.Context(), options{demo: true, graphics: "blocks"}, policy{})
	m.load(library)
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if cmd == nil {
		t.Fatal("no animation")
	}
	_, cmd = m.Update(cmd())
	first := m.View().Content
	if !strings.Contains(first, "GIF") || cmd == nil {
		t.Fatal("no new frame")
	}
	_, cmd = m.Update(cmd())
	if first == m.View().Content {
		t.Fatal("static GIF")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.graphics.player.active != nil {
		t.Fatal("offscreen playback")
	}
	if _, next := m.Update(cmd()); next != nil {
		t.Fatal("stale frame restarted animation")
	}
	m.o.still = true
	m.load(library)
	if _, cmd = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24}); cmd != nil {
		t.Fatal("motion disabled")
	}
}

func TestGIFDecisionUsesOneStoryboard(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec(cacheSchema); err != nil {
		t.Fatal(err)
	}
	p, _ := embeddedPolicy()
	p.Images.Model = "liquid/d1.3"
	b := testMeter(t, db, p.Budget)
	pic := demoGIF()
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		var body struct {
			State []struct {
				Type, Text string
				URL        struct{ URL string } `json:"image_url"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		count := 0
		hint := false
		for _, part := range body.State {
			if part.Type == "image_url" {
				count++
				if part.URL.URL != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(pic.Data) {
					t.Fatal("expected storyboard")
				}
			}
			if strings.Contains(part.Text, storyboardHint) {
				hint = true
			}
		}
		if count != 1 || !hint {
			t.Fatal("missing single annotated image")
		}
		return response(200, `{"usage":{"cost":0.000002},"answers":{"visual_1":{"type":"choice","choice":"Reaction","confidence":0.83},"death_wish":{"type":"noul","noul":0.02},"violence":{"type":"noul","noul":0},"ai_hostility":{"type":"noul","noul":0}}}`)
	})
	for range 2 {
		r := reply{Pictures: []picture{pic}}
		if _, err := p.decide(t.Context(), db, b, "fake", "Example", r); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal("billed twice", calls)
	}
}
