package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func prepareThreads(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS branches(uri TEXT PRIMARY KEY, expires INTEGER NOT NULL, data BLOB NOT NULL)")
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM branches WHERE expires<=?", time.Now().Unix())
	return err
}

// Cache each public branch independently. A reply count on the root cannot
// tell us whether someone has added a reply deeper in the tree.
func freshness(h http.Header) int {
	age := 0
	if v := h.Get("Age"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0
		}
		age = n
	}
	public := false
	ttl := 0
	for _, part := range strings.Split(strings.ToLower(strings.Join(h.Values("Cache-Control"), ",")), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "public":
			public = true
		case "private", "no-cache", "no-store":
			return 0
		case "max-age":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return 0
			}
			ttl = min(n, 30)
		}
	}
	if !public {
		return 0
	}
	return max(0, ttl-age)
}

func getBranch(ctx context.Context, db *sql.DB, uri string, fresh bool) (branch, bool, error) {
	var root branch
	var data []byte
	now := time.Now().Unix()
	err := db.QueryRowContext(ctx, "SELECT data FROM branches WHERE uri=? AND expires>?", uri, now).Scan(&data)
	if !fresh && err == nil && json.Unmarshal(data, &root) == nil && root.Post.URI == uri {
		return root, true, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return branch{}, false, err
	}
	var res struct{ Thread branch }
	var h http.Header
	err = requestHeaders(ctx, appView+"app.bsky.feed.getPostThread?depth=6&parentHeight=0&uri="+url.QueryEscape(uri), "", nil, &res, &h)
	if err != nil {
		return branch{}, false, err
	}
	if res.Thread.Post.URI != uri {
		return branch{}, false, fmt.Errorf("post unavailable: %s", uri)
	}
	if ttl := freshness(h); ttl > 0 {
		data, err = json.Marshal(res.Thread)
		if err != nil {
			return branch{}, false, err
		}
		_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO branches VALUES(?,?,?)", uri, now+int64(ttl), data)
	}
	return res.Thread, false, err
}
