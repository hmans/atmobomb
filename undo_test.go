package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLiveUndo(t *testing.T) {
	mockKeyring(t)
	ctx := t.Context()
	s := sky{"https://example.test/xrpc/", "did:me"}
	l := testLogin(t)
	db := testDB(t)
	g := graph{head: "old", following: []string{}, blocked: []string{"did:manual"}, synced: time.Now().Unix()}
	if err := g.save(ctx, db, s.did); err != nil {
		t.Fatal(err)
	}
	run := &blockRun{thread: "at://thread", reasons: map[string]string{"did:first": "test reason"}}
	var ids []string
	for i := range 101 {
		ids = append(ids, fmt.Sprintf("did:u%d", i))
	}
	ids[0] = "did:first"
	ids = append(ids, "did:manual")
	creates, deletes := 0, 0
	conflict := true
	prefix := "at://did:me/app.bsky.graph.block/"
	mock(t, func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/xrpc/com.atproto.sync.getLatestCommit":
			return response(200, `{"cid":"old"}`)
		case "/xrpc/com.atproto.repo.listRecords":
			return response(200, `{"records":[]}`)
		case "/xrpc/com.atproto.repo.applyWrites":
			var body struct {
				Writes []struct{ Value struct{ Subject string } }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			var receipts []receipt
			for _, w := range body.Writes {
				k := strings.TrimPrefix(w.Value.Subject, "did:")
				if k == "manual" {
					t.Fatal("included manual block")
				}
				receipts = append(receipts, receipt{prefix + k, "cid-" + k})
			}
			creates++
			data, _ := json.Marshal(obj{"results": receipts, "commit": obj{"cid": "new"}})
			return response(200, string(data))
		case "/xrpc/com.atproto.repo.getRecord":
			q := r.URL.Query()
			k := q.Get("rkey")
			if q.Get("repo") != s.did || q.Get("collection") != blockCollection || q.Has("cid") || k == "manual" {
				t.Fatal("unsafe record lookup", q)
			}
			uri, cid, subject, typ := prefix+k, "cid-"+k, "did:"+k, blockCollection
			switch k {
			case "u1":
				cid = "replacement"
			case "u2":
				subject = "did:unrelated"
			case "u3":
				uri = prefix + "other"
			case "u4":
				return response(400, `{"error":"RecordNotFound"}`)
			case "u5":
				typ = "app.bsky.graph.follow"
			}
			data, _ := json.Marshal(obj{"uri": uri, "cid": cid, "value": obj{"$type": typ, "subject": subject}})
			return response(200, string(data))
		case "/xrpc/com.atproto.repo.deleteRecord":
			var body struct{ Repo, Collection, Rkey, SwapRecord string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Repo != s.did || body.Collection != blockCollection || body.SwapRecord != "cid-"+body.Rkey || r.Header.Get("Authorization") != "DPoP token" || r.Header.Get("DPoP") == "" || slices.Contains([]string{"u1", "u2", "u3", "u4", "u5", "manual"}, body.Rkey) {
				t.Fatal("unsafe delete", body)
			}
			if body.Rkey == "u6" && conflict {
				return response(400, `{"error":"InvalidSwap"}`)
			}
			deletes++
			return response(200, "{}")
		}
		t.Fatal(r.URL)
		return nil
	})
	n, err := s.block(ctx, db, l, ids, nil, run)
	if err != nil || n != 101 || creates != 2 || run.id == 0 {
		t.Fatal(n, err, creates)
	}
	entries, err := liveEntries(ctx, db, s.did, 0, true)
	if err != nil || len(entries) != 101 || entries[0].reason != "test reason" || entries[100].run != run.id || entries[100].thread != run.thread {
		t.Fatal(err, len(entries))
	}
	if others, err := liveEntries(ctx, db, "did:other", run.id, true); err != nil || len(others) != 0 {
		t.Fatal("wrong owner")
	}
	removed, skipped, err := s.undoBlocks(ctx, db, l, entries)
	if err == nil || !strings.Contains(err.Error(), "InvalidSwap") || removed != 1 || skipped != 5 {
		t.Fatal(removed, skipped, err)
	}
	conflict = false
	pending, err := liveEntries(ctx, db, s.did, run.id, true)
	if err != nil || len(pending) != 95 || pending[0].subject != "did:u6" {
		t.Fatal("lost partial progress", err, len(pending))
	}
	removed, skipped, err = s.undoBlocks(ctx, db, l, pending)
	if err != nil || removed != 95 || skipped != 0 || deletes != 96 {
		t.Fatal(removed, skipped, deletes, err)
	}
	pending, err = liveEntries(ctx, db, s.did, 0, true)
	if err != nil || len(pending) != 0 {
		t.Fatal(err, len(pending))
	}
	cached, hit, err := loadGraph(ctx, db, s.did)
	if err != nil || !hit || !slices.Contains(cached.blocked, "did:manual") || !slices.Contains(cached.blocked, "did:u1") || slices.Contains(cached.blocked, "did:first") {
		t.Fatal("cache mismatch")
	}
}

func TestUndoRejectsInvalidReceipts(t *testing.T) {
	mock(t, func(r *http.Request) *http.Response { t.Fatal("unexpected request", r.URL); return nil })
	s := sky{"https://example.test/xrpc/", "did:me"}
	for _, uri := range []string{"", "at://did:other/app.bsky.graph.block/key", "at://did:me/app.bsky.graph.follow/key", "at://did:me/app.bsky.graph.block/../key", "at://did:me/app.bsky.graph.block/."} {
		_, status, err := s.verifyBlock(t.Context(), liveEntry{uri: uri, cid: "cid", subject: "did:other"})
		if err != nil || status != "unverified" {
			t.Fatal(uri, status, err)
		}
	}
	l := testLogin(t)
	l.Session.Scopes = []string{"atproto", "repo:app.bsky.graph.block?action=create"}
	if err := l.check(s); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatal("old session accepted")
	}
}

func TestLiveUndoCommandCancel(t *testing.T) {
	mockKeyring(t)
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	l := testLogin(t)
	l.Session.AccountDID = "did:plc:abc123"
	l.Session.HostURL = "https://test.bsky.network"
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	db, err := openMirror()
	if err != nil {
		t.Fatal(err)
	}
	g := graph{head: "old", following: []string{}, blocked: []string{"did:friend"}}
	if err := g.saveBatch(t.Context(), db, string(l.Session.AccountDID), g.blocked, []receipt{{"at://did:plc:abc123/app.bsky.graph.block/key", "cid"}}, &blockRun{thread: "thread"}); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock(t, func(r *http.Request) *http.Response {
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		switch r.URL.Host {
		case "public.api.bsky.app":
			return response(200, `{"did":"did:plc:abc123"}`)
		case "plc.directory":
			return response(200, `{"id":"did:plc:abc123","service":[{"type":"AtprotoPersonalDataServer","serviceEndpoint":"https://test.bsky.network"}]}`)
		}
		t.Fatal("unexpected request", r.URL)
		return nil
	})
	for _, test := range []struct{ name, want string }{{"history", "did:friend"}, {"undo", "Cancelled."}} {
		cmd := newCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetIn(strings.NewReader("\n"))
		cmd.SetArgs([]string{test.name, "1", "--account", "me.test"})
		if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), test.want) {
			t.Fatal(err, out.String())
		}
	}
}

func TestLocalHistoryFlags(t *testing.T) {
	mockKeyring(t)
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	mock(t, func(r *http.Request) *http.Response { t.Fatal("unexpected Bluesky request", r.URL); return nil })
	db, err := openMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := saveSimulation(db, "did:me", "@me.test", "thread", &simulation{targets: []simulationTarget{{DID: "did:test"}}, ready: 1}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, want string }{{"history", "DRY RUN"}, {"undo", "marked undone"}, {"history", "UNDONE"}} {
		cmd := newCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{test.name, "1", "--dry-run", "--account", "me.test"})
		if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), test.want) {
			t.Fatal(err, out.String())
		}
	}
}
