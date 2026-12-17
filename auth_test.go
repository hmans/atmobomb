package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/zalando/go-keyring"
)

func mockKeyring(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
}

func testLogin(t *testing.T) loginData {
	t.Helper()
	priv, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatal(err)
	}
	return loginData{Handle: "me.test", Session: oauth.ClientSessionData{
		AccountDID: "did:me", SessionID: "random-state", HostURL: "https://example.test",
		Scopes: []string{"atproto", blockScope}, AccessToken: "token", RefreshToken: "refresh",
		AuthServerURL: "https://auth.test", AuthServerTokenEndpoint: "https://auth.test/token", DPoPPrivateKeyMultibase: priv.Multibase(),
	}}
}

func TestOAuthCallback(t *testing.T) {
	mockKeyring(t)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	app := oauthApp(ln.Addr().String())
	if app.Config.ClientID != oauthApp("").Config.ClientID || app.Config.IsConfidential() || strings.Join(app.Config.Scopes, " ") != "atproto repo:app.bsky.graph.block?action=create&action=delete" {
		t.Fatal("incorrect public client")
	}
	sample := testLogin(t).Session
	sample.AccountDID = "did:plc:abc123"
	dir := identity.NewMockDirectory()
	dir.Insert(identity.Identity{DID: sample.AccountDID, Handle: "me.test", Services: map[string]identity.ServiceEndpoint{"atproto_pds": {URL: sample.HostURL}}})
	app.Dir = dir
	err = app.Store.SaveAuthRequestInfo(ctx, oauth.AuthRequestData{State: sample.SessionID, AuthServerURL: sample.AuthServerURL, AuthServerTokenEndpoint: sample.AuthServerTokenEndpoint, AccountDID: &sample.AccountDID, DPoPPrivateKeyMultibase: sample.DPoPPrivateKeyMultibase, PKCEVerifier: "verifier"})
	if err != nil {
		t.Fatal(err)
	}
	app.Client.Transport = roundTrip(func(req *http.Request) *http.Response {
		if req.URL.String() != sample.AuthServerTokenEndpoint || req.FormValue("code_verifier") != "verifier" || req.Header.Get("DPoP") == "" || req.FormValue("redirect_uri") != app.Config.CallbackURL {
			t.Error("wrong token request")
		}
		return response(200, `{"access_token":"token","refresh_token":"refresh","sub":"did:plc:abc123","scope":"atproto repo:app.bsky.graph.block?action=create&action=delete"}`)
	})
	done := make(chan error, 1)
	s := sky{sample.HostURL + "/xrpc/", string(sample.AccountDID)}
	go func() { done <- awaitLogin(ctx, ln, app, s, "me.test") }()
	for _, state := range []string{"wrong", sample.SessionID} {
		req, _ := http.NewRequestWithContext(ctx, "GET", app.Config.CallbackURL+"?iss=https://auth.test&code=abc&state="+state, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if (resp.StatusCode == 200) != (state == sample.SessionID) {
			t.Fatal(resp.StatusCode)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	l, err := currentLogin()
	if err != nil || l.check(s) != nil {
		t.Fatal("missing session", err)
	}
	cmd := newCommand()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"whoami"})
	if err := cmd.Execute(); err != nil || strings.TrimSpace(buf.String()) != "@me.test  did:plc:abc123" {
		t.Fatal("whoami")
	}
	if l.check(sky{"https://other.test/xrpc/", s.did}) == nil {
		t.Fatal("wrong server")
	}
	l.Session.Scopes = []string{"atproto"}
	if l.check(s) == nil {
		t.Fatal("missing block scope")
	}
	cmd = newCommand()
	cmd.SetArgs([]string{"logout"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "signed out locally") {
		t.Fatal("expected local logout without revocation endpoint", err)
	}
	if _, err := currentLogin(); err == nil {
		t.Fatal("session not deleted")
	}
}

func TestOAuthAutoRefresh(t *testing.T) {
	mockKeyring(t)
	l := testLogin(t)
	l.Session.AccountDID = "did:plc:abc123"
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	sess, err := l.resume(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sess.Client.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.FormValue("refresh_token") != "refresh" || r.Header.Get("DPoP") == "" {
			t.Error("missing refresh proof")
		}
		return response(200, `{"access_token":"rotated","refresh_token":"next"}`)
	})
	calls := 0
	mock(t, func(r *http.Request) *http.Response {
		calls++
		b, err := io.ReadAll(r.Body)
		if err != nil || string(b) != "{}" || r.Header.Get("DPoP") == "" {
			t.Fatal("missing request body or proof")
		}
		switch calls {
		case 1:
			res := response(401, "")
			res.Header = http.Header{"Www-Authenticate": {`DPoP error="use_dpop_nonce"`}, "Dpop-Nonce": {"nonce"}}
			return res
		case 2:
			res := response(401, "")
			res.Header = http.Header{"Www-Authenticate": {`DPoP error="invalid_token"`}}
			return res
		}
		if r.Header.Get("Authorization") != "DPoP rotated" {
			t.Fatal("stale authorization")
		}
		return response(200, "{}")
	})
	req, _ := http.NewRequestWithContext(t.Context(), "POST", l.Session.HostURL+"/xrpc/com.atproto.repo.applyWrites", strings.NewReader("{}"))
	res, err := sess.DoWithAuth(client, req, "com.atproto.repo.applyWrites")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	saved, err := currentLogin()
	if err != nil || calls != 3 || saved.Session.RefreshToken != "next" || saved.Session.DPoPHostNonce != "nonce" {
		t.Fatal("refresh not persisted", calls, err)
	}
}

func TestChangedOAuthSession(t *testing.T) {
	mockKeyring(t)
	l := testLogin(t)
	l.Session.AccountDID = "did:plc:abc123"
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	old, err := l.resume(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	next := l
	next.Session.SessionID = "another-session"
	if err := next.save(); err != nil {
		t.Fatal(err)
	}
	old.UpdateHostDPoPNonce(t.Context(), "new-nonce")
	current, err := currentLogin()
	if err != nil || current.Session.SessionID != next.Session.SessionID || l.saveErr == nil {
		t.Fatal("old session replaced current login")
	}
}
