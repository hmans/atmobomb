package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var errRecordNotFound = errors.New("record not found")

const appView = "https://public.api.bsky.app/xrpc/"

var client = &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type obj = map[string]any

func request(ctx context.Context, endpoint, token string, body, out any) error {
	return requestHeaders(ctx, endpoint, token, body, out, nil)
}

func requestHeaders(ctx context.Context, endpoint, token string, body, out any, headers *http.Header) error {
	return sendRequest(ctx, endpoint, token, body, out, headers, client.Do)
}

func sendRequest(ctx context.Context, endpoint, token string, body, out any, headers *http.Header, do func(*http.Request) (*http.Response, error)) error {
	method := "GET"
	var data []byte
	if body != nil {
		method = "POST"
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	for retry := 0; ; retry++ {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
		if err != nil {
			return err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := do(req)
		if err != nil {
			return err
		}
		if endpoint != decisions && endpoint != memeEndpoint && endpoint != embeddingEndpoint && res.StatusCode == 429 && retry < 3 {
			res.Body.Close()
			delay := time.Second << retry
			if n, err := time.ParseDuration(res.Header.Get("Retry-After") + "s"); err == nil && n > delay {
				delay = n
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
				continue
			}
		}
		defer res.Body.Close()
		dec := json.NewDecoder(io.LimitReader(res.Body, 64<<20))
		if res.StatusCode != 200 {
			var e struct{ Error string }
			_ = dec.Decode(&e)
			if e.Error == "RecordNotFound" && (res.StatusCode == 400 || res.StatusCode == 404) {
				return errRecordNotFound
			}
			return fmt.Errorf("%s: HTTP %d %s", req.URL.Path, res.StatusCode, e.Error)
		}
		if headers != nil {
			*headers = res.Header
		}
		return dec.Decode(out)
	}
}

var postPath = regexp.MustCompile(`^/profile/([a-zA-Z0-9.:-]+)/post/([a-zA-Z0-9._~:-]+)/?$`)
var pdsHost = regexp.MustCompile(`^https://[a-z0-9.-]+\.bsky\.network$`)

func resolve(ctx context.Context, handle string) (string, error) {
	var profile struct{ DID string }
	err := request(ctx, appView+"app.bsky.actor.getProfile?actor="+url.QueryEscape(strings.TrimPrefix(handle, "@")), "", nil, &profile)
	if err == nil && !strings.HasPrefix(profile.DID, "did:") {
		err = fmt.Errorf("missing account DID")
	}
	return profile.DID, err
}

type sky struct{ base, did string }

func account(ctx context.Context, handle string) (sky, error) {
	did, err := resolve(ctx, handle)
	if err != nil {
		return sky{}, err
	}
	if !strings.HasPrefix(did, "did:plc:") {
		return sky{}, fmt.Errorf("only Bluesky-hosted PLC accounts supported")
	}
	var doc struct {
		ID      string
		Service []struct{ Type, ServiceEndpoint string }
	}
	if err = request(ctx, "https://plc.directory/"+did, "", nil, &doc); err != nil {
		return sky{}, err
	}
	for _, s := range doc.Service {
		if doc.ID == did && s.Type == "AtprotoPersonalDataServer" && pdsHost.MatchString(s.ServiceEndpoint) {
			return sky{s.ServiceEndpoint + "/xrpc/", did}, nil
		}
	}
	return sky{}, fmt.Errorf("no trusted Bluesky PDS for account")
}

func (s sky) writer(ctx context.Context, login *loginData, method syntax.NSID) (func(*http.Request) (*http.Response, error), error) {
	if err := login.check(s); err != nil {
		return nil, err
	}
	session, err := login.resume(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot resume OAuth session. Run atmobomb login")
	}
	return func(req *http.Request) (*http.Response, error) {
		res, err := session.DoWithAuth(client, req, method)
		if err != nil && strings.Contains(err.Error(), "refresh OAuth tokens") {
			return nil, fmt.Errorf("OAuth refresh failed. Run atmobomb login")
		}
		return res, err
	}, nil
}

// Require the same repository commit for the follow check and each write.
func (s sky) block(ctx context.Context, db *sql.DB, login loginData, ids []string, progress report, run *blockRun) (int, error) {
	do, err := s.writer(ctx, &login, "com.atproto.repo.applyWrites")
	if err != nil {
		return 0, err
	}
	g, err := s.snapshot(ctx, db, beforeBlock, progress)
	if err != nil {
		return 0, err
	}
	var writes []obj
	var targets []string
	for _, id := range ids {
		if !strings.HasPrefix(id, "did:") || g.protected[id] {
			continue
		}
		g.protected[id] = true
		targets = append(targets, id)
		writes = append(writes, obj{"$type": "com.atproto.repo.applyWrites#create", "collection": "app.bsky.graph.block", "value": obj{"$type": "app.bsky.graph.block", "subject": id, "createdAt": time.Now().UTC().Format(time.RFC3339Nano)}})
	}
	n := 0
	total := len(writes)
	progress.update(apply, 0, total, fmt.Sprintf("%d skipped", len(ids)-total))
	for len(writes) > 0 {
		batch := writes[:min(len(writes), 100)]
		// Another review may have marked an account safe during a prior batch.
		if n > 0 {
			safe := map[string]bool{}
			if err := protectSafe(ctx, db, s.did, safe); err != nil {
				return n, err
			}
			for _, did := range targets[n : n+len(batch)] {
				if safe[did] {
					return n, fmt.Errorf("safe list changed, review remaining accounts again")
				}
			}
		}
		var result struct {
			Commit  struct{ CID string }
			Results []receipt
		}
		err = sendRequest(ctx, s.base+"com.atproto.repo.applyWrites", "", obj{"repo": s.did, "swapCommit": g.head, "writes": batch}, &result, nil, do)
		if err != nil {
			return n, err
		}
		added := targets[n : n+len(batch)]
		n += len(batch)
		g.head = result.Commit.CID
		g.blocked = append(g.blocked, added...)
		// A cancellation cannot roll back a batch that the server confirmed.
		if err = g.saveBatch(context.WithoutCancel(ctx), db, s.did, added, result.Results, run); err != nil {
			return n, fmt.Errorf("could not save confirmed blocks: %w", err)
		}
		progress.update(apply, n, total, fmt.Sprintf("%d confirmed", n))
		writes = writes[len(batch):]
		if login.saveErr != nil {
			return n, fmt.Errorf("session update failed. Run atmobomb login: %w", login.saveErr)
		}
		if result.Commit.CID == "" && len(writes) > 0 {
			return n, fmt.Errorf("missing next commit")
		}
	}
	return n, nil
}

type postEmbed struct {
	Type      string `json:"$type"`
	Images    []struct{ Fullsize, Thumb, Alt string }
	Media     *postEmbed
	External  *struct{ URI, Thumb string }
	Thumbnail string
	Items     []postEmbed
}
type post struct {
	CID    string
	Embed  postEmbed
	URI    string
	Author struct{ DID, Handle string }
	Record struct {
		Text      string
		CreatedAt string
		Embed     struct {
			Type  string `json:"$type"`
			Media struct {
				Type string `json:"$type"`
			}
		}
	}
	ReplyCount int
}

type branch struct {
	Post    post
	Replies []branch
}

type reply struct {
	Theme        *themeLabel
	ParentURI    string
	ParentHandle string
	Post         post
	Parent       string
	Media        bool
	Scores       map[string]float64
	Pictures     []picture
	Manual       string
}

type thread struct {
	visual      *visualIndex
	ThemeStatus string
	feed        *scanFeed
	MemeStatus  string
	Snapshot    bool
	Synced      int64
	Root        post
	Replies     []reply
	Gaps        int
	Excluded    int
	Cached      int
}

func threadURI(ctx context.Context, link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil || u.Host != "bsky.app" || u.Scheme != "https" {
		return "", fmt.Errorf("expected https://bsky.app/profile/…/post/…")
	}
	m := postPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", fmt.Errorf("invalid post URL")
	}
	id, err := resolve(ctx, m[1])
	if err != nil {
		return "", err
	}
	return "at://" + id + "/app.bsky.feed.post/" + m[2], nil
}

func makeReply(p, parent post) reply {
	embed := p.Record.Embed
	media := strings.Contains(embed.Type+embed.Media.Type, ".images") || strings.Contains(embed.Type+embed.Media.Type, ".video")
	pics := p.Embed.pictures()
	return reply{Post: p, ParentURI: parent.URI, ParentHandle: parent.Author.Handle, Parent: parent.Record.Text, Media: media || len(pics) > 0 || strings.Contains(embed.Type, ".gallery"), Pictures: pics}
}

func download(ctx context.Context, db *sql.DB, link string, progress report) (thread, error) {
	uri, err := threadURI(ctx, link)
	if err != nil {
		return thread{}, err
	}
	return loadThread(ctx, db, uri, progress, scanOptions{})
}

func crawl(ctx context.Context, db *sql.DB, anchor string, progress report, fresh bool, opt scanOptions) (thread, error) {
	var t thread
	queue := []string{anchor}
	seen, loaded := map[string]bool{}, map[string]bool{}
	for len(queue) > 0 {
		uri := queue[0]
		queue = queue[1:]
		if loaded[uri] {
			continue
		}
		loaded[uri] = true
		root, cached, err := getBranch(ctx, db, uri, fresh)
		if err != nil {
			return t, err
		}
		before := len(t.Replies)
		if t.Root.URI == "" {
			t.Root = root.Post
			seen[uri] = true
		}
		var walk func(branch)
		walk = func(b branch) {
			if b.Post.ReplyCount > len(b.Replies) {
				if b.Post.URI == uri {
					t.Gaps++
				} else {
					queue = append(queue, b.Post.URI)
				}
			}
			for _, child := range b.Replies {
				p := child.Post
				if p.URI == "" || !strings.HasPrefix(p.Author.DID, "did:") {
					t.Gaps++
					continue
				}
				if !seen[p.URI] {
					seen[p.URI] = true
					opt.publish(t.Root, p)
					t.Replies = append(t.Replies, makeReply(p, b.Post))
				}
				walk(child)
			}
		}
		walk(root)
		if cached {
			t.Cached += len(t.Replies) - before
		}
		progress.update(fetch, len(t.Replies), 0, fmt.Sprintf("%d replies · %d gaps", len(t.Replies), t.Gaps))
	}
	return t, nil
}
