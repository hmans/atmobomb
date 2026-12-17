package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"strings"

	"github.com/corona10/goimagehash"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type imageClass struct {
	Name       string
	Confidence float64
}

type picture struct {
	bad      *badMatch
	vector   []float32
	Group    string
	Meme     memeLabel
	Class    imageClass
	URL, Alt string
	Data     []byte
	Hash     uint64
	Known    bool
}

func (e postEmbed) pictures() []picture {
	var pics []picture
	for _, im := range e.Images {
		src := im.Fullsize
		if src == "" {
			src = im.Thumb
		}
		pics = append(pics, picture{URL: src, Alt: im.Alt})
	}
	if e.Media != nil {
		pics = append(pics, e.Media.pictures()...)
	}
	for _, item := range e.Items {
		pics = append(pics, item.pictures()...)
	}
	if e.Thumbnail != "" {
		pics = append(pics, picture{URL: e.Thumbnail, Alt: "Video still"})
	}
	if e.External != nil {
		u, err := url.Parse(e.External.URI)
		if err == nil && (strings.HasSuffix(u.Hostname(), ".klipy.com") || strings.HasSuffix(u.Hostname(), ".tenor.com")) {
			pics = append(pics, picture{URL: e.External.Thumb, Alt: "GIF thumbnail"})
		}
	}
	return pics[:min(len(pics), 4)]
}

func thumbnail(src image.Image, width, height int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

func fetchImage(ctx context.Context, src string, maxDim int) ([]byte, error) {
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" || u.Host != "cdn.bsky.app" || u.User != nil {
		return nil, fmt.Errorf("unsupported image host")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("image HTTP %d", resp.StatusCode)
	}
	const limit = 5 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, fmt.Errorf("image unavailable or too large")
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(raw))
	w, h := size.Width, size.Height
	if err != nil || min(w, h) < 1 || max(w, h) > 16384 || w*h > 16000000 {
		return nil, fmt.Errorf("invalid image dimensions")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	scale := max(w, h, maxDim)
	dst := thumbnail(img, max(1, w*maxDim/scale), max(1, h*maxDim/scale))
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (pic *picture) load(ctx context.Context, cache *sql.DB, opt imageOptions, offline bool) error {
	key := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", opt.MaxDimension, pic.URL)))
	if opt.Cache {
		err := cache.QueryRowContext(ctx, "SELECT data FROM pictures WHERE hash=?", key[:]).Scan(&pic.Data)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	if len(pic.Data) == 0 {
		if offline {
			return sql.ErrNoRows
		}
		data, err := fetchImage(ctx, pic.URL, opt.MaxDimension)
		if err != nil {
			return err
		}
		pic.Data = data
		if opt.Cache {
			if _, err = cache.ExecContext(ctx, "INSERT OR REPLACE INTO pictures VALUES(?,?,unixepoch())", key[:], data); err != nil {
				return err
			}
		}
	}
	return pic.fingerprint()
}

func (pic *picture) fingerprint() error {
	img, err := jpeg.Decode(bytes.NewReader(pic.Data))
	if err != nil {
		return err
	}
	hash, err := goimagehash.PerceptionHash(img)
	if err == nil {
		pic.Hash = hash.GetHash()
	}
	return err
}

func similar(a, b uint64, distance int) bool { return bits.OnesCount64(a^b) <= distance }

func readLibrary(ctx context.Context, db *sql.DB) ([]uint64, error) {
	rows, err := db.QueryContext(ctx, "SELECT fingerprint FROM memes")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hashes []uint64
	for rows.Next() {
		var h int64
		if err = rows.Scan(&h); err != nil {
			return nil, err
		}
		hashes = append(hashes, uint64(h))
	}
	return hashes, rows.Err()
}

// One loader per scan. A single worker owns the URL cache until the
// thread is complete, then the main scan picks up any remaining images.
type imageLoader struct {
	offline     bool
	db, library *sql.DB
	opt         imageOptions
	feed        *scanFeed
	known       []uint64
	unique      map[string]picture
}

func (p policy) newImageLoader(ctx context.Context, db, library *sql.DB, feed *scanFeed) (*imageLoader, error) {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS pictures(hash BLOB PRIMARY KEY,data BLOB NOT NULL,created INTEGER NOT NULL);
 DELETE FROM pictures WHERE created<unixepoch()-604800;`)
	if err != nil {
		return nil, err
	}
	known, err := readLibrary(ctx, library)
	if err != nil {
		return nil, err
	}
	return &imageLoader{db: db, library: library, opt: p.Images, feed: feed, known: known, unique: make(map[string]picture)}, nil
}

func (l *imageLoader) load(ctx context.Context, pic *picture) {
	if prior, ok := l.unique[pic.URL]; ok {
		pic.Data, pic.Hash, pic.Known = prior.Data, prior.Hash, prior.Known
		return
	}
	if err := pic.load(ctx, l.db, l.opt, l.offline); err != nil {
		pic.Data = nil
	} else {
		if l.opt.Similarity.Enabled {
			for _, h := range l.known {
				if similar(pic.Hash, h, l.opt.Similarity.Distance) {
					pic.Known = true
					break
				}
			}
		}
		if l.feed != nil && l.opt.Enabled {
			var name string
			digest := fmt.Sprintf("%x", sha256.Sum256(pic.Data))
			if err := l.library.QueryRowContext(ctx, "SELECT name FROM meme_labels WHERE digest=?", digest).Scan(&name); err == nil {
				l.feed.text(name, true)
			}
		}
	}
	l.unique[pic.URL] = *pic
}

func (l *imageLoader) finish(ctx context.Context, t *thread, progress report) error {
	total, done := 0, 0
	for _, r := range t.Replies {
		total += len(r.Pictures)
	}
	for i := range t.Replies {
		for j := range t.Replies[i].Pictures {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			pic := &t.Replies[i].Pictures[j]
			progress.update(fetch, done, total, fmt.Sprintf("Image %d / %d", done+1, total))
			done++
			l.load(ctx, pic)
		}
	}
	return nil
}

// A small test card for the offline demo and the opt-in integration test.
func demoPicture() picture {
	card := image.NewRGBA(image.Rect(0, 0, 180, 120))
	for y := range 120 {
		for x := range 180 {
			c := color.RGBA{27, 20, 48, 255}
			dx, dy := x-90, y-60
			if dx*dx+dy*dy < 49*49 {
				c = color.RGBA{255, 192, 60, 255}
				if (dx-18)*(dx-18)+(dy+12)*(dy+12) < 36 || (dx+18)*(dx+18)+(dy+12)*(dy+12) < 36 || dy > 9 && dx*dx+dy*dy < 27*27 {
					c = color.RGBA{50, 20, 55, 255}
				}
			}
			card.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, card, nil)
	pic := picture{Data: buf.Bytes(), Alt: "Offline test card"}
	_ = pic.fingerprint()
	return pic
}

// Do not let a slow CDN stall thread traversal. If the queue fills, finish
// loads the remaining URLs from the final, filtered thread.
func (l *imageLoader) streamThread(ctx context.Context, uri string, progress report, opt scanOptions, protected map[string]bool) (thread, error) {
	if l.feed == nil {
		return loadThread(ctx, l.db, uri, progress, opt)
	}
	worker, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan picture, 32)
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		for pic := range jobs {
			select {
			case <-stop:
				return
			default:
			}
			if worker.Err() != nil {
				return
			}
			l.load(worker, &pic)
		}
	}()
	opt.onReply = func(p post) {
		if protected[p.Author.DID] {
			return
		}
		l.feed.text(p.Record.Text, false)
		for _, pic := range p.Embed.pictures() {
			select {
			case jobs <- pic:
			default:
				return
			}
		}
	}
	t, err := loadThread(ctx, l.db, uri, progress, opt)
	if err != nil {
		cancel()
	}
	close(stop)
	close(jobs)
	<-done
	return t, err
}
