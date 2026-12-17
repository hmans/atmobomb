package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

const blockScope = "repo:app.bsky.graph.block?action=create&action=delete"
const keyringService = "atmobomb.oauth"
const keyringAccount = "current"

// Keep the public client ID stable across launches. Only the redirect URI
// for this authorization request needs the ephemeral loopback port.
func oauthApp(addr string) *oauth.ClientApp {
	cfg := oauth.NewLocalhostConfig("http://127.0.0.1/callback", []string{"atproto", blockScope})
	if addr != "" {
		cfg.CallbackURL = "http://" + addr + "/callback"
	}
	cfg.UserAgent = "atmobomb"
	app := oauth.NewClientApp(&cfg, oauth.NewMemStore())
	app.Client.CheckRedirect = client.CheckRedirect
	return app
}

type loginData struct {
	Handle  string
	Session oauth.ClientSessionData
	saveErr error
}

func (l loginData) check(s sky) error {
	d := l.Session
	if string(d.AccountDID) != s.did || d.HostURL+"/xrpc/" != s.base {
		return fmt.Errorf("Bluesky account or server mismatch. Run atmobomb login for the selected account")
	}
	return l.checkScopes()
}

func (l loginData) checkScopes() error {
	d := l.Session
	if !slices.Contains(d.Scopes, "atproto") || !slices.Contains(d.Scopes, blockScope) {
		return fmt.Errorf("missing create/delete permission. Run atmobomb login again")
	}
	if d.AccessToken == "" || d.SessionID == "" || d.DPoPPrivateKeyMultibase == "" {
		return fmt.Errorf("incomplete OAuth session. Run atmobomb login")
	}
	return nil
}

func (l loginData) save() error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err = keyring.Set(keyringService, keyringAccount, string(data)); err != nil {
		return fmt.Errorf("cannot save OAuth session in system keyring: %w", err)
	}
	return nil
}

func currentLogin() (loginData, error) {
	var l loginData
	raw, err := keyring.Get(keyringService, keyringAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return l, fmt.Errorf("no saved session. Run atmobomb login or use --dry-run")
	}
	if err != nil {
		return l, fmt.Errorf("cannot read system keyring: %w", err)
	}
	if json.Unmarshal([]byte(raw), &l) != nil || l.Handle == "" || l.Session.AccountDID == "" {
		return loginData{}, fmt.Errorf("invalid session. Run atmobomb login")
	}
	return l, nil
}

func (l *loginData) resume(ctx context.Context) (*oauth.ClientSession, error) {
	app := oauthApp("")
	if err := app.Store.SaveSession(ctx, l.Session); err != nil {
		return nil, err
	}
	session, err := app.ResumeSession(ctx, l.Session.AccountDID, l.Session.SessionID)
	if err != nil {
		return nil, err
	}
	session.PersistSessionCallback = func(_ context.Context, data *oauth.ClientSessionData) {
		// A logout or a new login in another terminal supersedes this session.
		current, err := currentLogin()
		if err != nil || current.Session.SessionID != l.Session.SessionID || current.Session.RefreshToken != l.Session.RefreshToken {
			l.saveErr = fmt.Errorf("stored OAuth session changed")
			return
		}
		l.Session = *data
		l.saveErr = l.save()
	}
	return session, nil
}

func authCommands(o *options) []*cobra.Command {
	login := &cobra.Command{Use: "login [handle]", Short: "Authorize creating and undoing blocks in your browser", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := config(o.path)
			if err != nil {
				return err
			}
			handle := o.handle(p)
			if len(args) > 0 {
				handle = args[0]
			}
			handle = strings.TrimPrefix(handle, "@")
			if handle == "" {
				return fmt.Errorf("use atmobomb login HANDLE or set handle in atmobomb.toml")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
			defer cancel()
			s, err := account(ctx, handle)
			if err != nil {
				return err
			}
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				return err
			}
			defer ln.Close()
			app := oauthApp(ln.Addr().String())
			link, err := app.StartAuthFlow(ctx, s.did)
			if err != nil {
				return fmt.Errorf("cannot start Bluesky login: %w", err)
			}
			cmd.Printf("Authorize @%s in your browser. Waiting for up to five minutes…\n", clean(handle))
			if err := launchBrowser(link); err != nil {
				cmd.Printf("Open this login URL in your browser:\n%s\n", clean(link))
			}
			if err := awaitLogin(ctx, ln, app, s, handle); err != nil {
				return err
			}
			cmd.Printf("Signed in as @%s.\n", clean(handle))
			return nil
		}}
	who := &cobra.Command{Use: "whoami", Short: "Show the account saved in the system keyring", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		l, err := currentLogin()
		if err != nil {
			return err
		}
		cmd.Printf("@%s  %s\n", clean(l.Handle), clean(string(l.Session.AccountDID)))
		return nil
	}}
	logout := &cobra.Command{Use: "logout", Short: "Revoke the current session and remove it from the system keyring", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		l, err := currentLogin()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
		defer cancel()
		sess, err := l.resume(ctx)
		if err == nil {
			err = sess.RevokeSession(ctx)
		}
		if delErr := keyring.Delete(keyringService, keyringAccount); delErr != nil {
			return fmt.Errorf("cannot remove local session: %w", delErr)
		}
		if err != nil {
			return fmt.Errorf("signed out locally. Could not confirm revocation on Bluesky")
		}
		cmd.Println("Signed out.")
		return nil
	}}
	return []*cobra.Command{login, who, logout}
}

func awaitLogin(ctx context.Context, ln net.Listener, app *oauth.ClientApp, s sky, handle string) error {
	result := make(chan error, 1)
	var claimed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		params := r.URL.Query()
		state := params.Get("state")
		if r.Method != "GET" || r.Host != ln.Addr().String() || state == "" {
			http.Error(w, "Invalid callback", 400)
			return
		}
		if _, err := app.Store.GetAuthRequestInfo(ctx, state); err != nil || !claimed.CompareAndSwap(false, true) {
			http.Error(w, "Unknown login request", 400)
			return
		}
		d, err := app.ProcessCallback(ctx, params)
		if err != nil {
			err = fmt.Errorf("Bluesky login cancelled or rejected. Run atmobomb login to retry")
		} else {
			l := loginData{Handle: handle, Session: *d}
			if err = l.check(s); err == nil {
				err = l.save()
			}
		}
		if err != nil {
			http.Error(w, "Login failed. Return to Atmobomb.", 400)
		} else {
			fmt.Fprintln(w, "Signed in. You can close this tab and return to Atmobomb.")
		}
		result <- err
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16384}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(ln) }()
	defer srv.Close()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-stopped:
		return err
	case err := <-result:
		stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(stop)
		return err
	}
}
