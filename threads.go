package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// The linked post is the anchor even when it is itself a reply.
// Only decode one level, even if the server sends a deeper tree.
func directReplies(ctx context.Context, uri string, old thread) (thread, error) {
	var res struct {
		Thread struct {
			Post    post
			Replies []struct{ Post post }
		}
	}
	endpoint := appView + "app.bsky.feed.getPostThread?depth=1&parentHeight=0&uri=" + url.QueryEscape(uri)
	if err := request(ctx, endpoint, "", nil, &res); err != nil {
		return thread{}, err
	}
	t := thread{Root: res.Thread.Post}
	if t.Root.URI != uri {
		return thread{}, fmt.Errorf("post unavailable: %s", uri)
	}
	prior := map[string]string{}
	for _, r := range old.Replies {
		prior[r.Post.URI] = r.Post.CID
	}
	seen := map[string]bool{uri: true}
	for _, child := range res.Thread.Replies {
		p := child.Post
		if p.URI == "" || !strings.HasPrefix(p.Author.DID, "did:") || seen[p.URI] {
			continue
		}
		if ref := p.Record.Reply; ref == nil || ref.Parent.URI != uri {
			continue
		}
		seen[p.URI] = true
		if p.CID != "" && prior[p.URI] == p.CID {
			t.Cached++
		}
		t.Replies = append(t.Replies, makeReply(p, t.Root))
	}
	t.Gaps = max(0, t.Root.ReplyCount-len(t.Replies))
	return t, nil
}
