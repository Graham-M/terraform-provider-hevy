package main

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// All token values are fake.

type fixture struct {
	cfg  config
	out  *bytes.Buffer
	path string
}

// newFixture returns a config whose Open hook plays the browser and the auth
// worker: it parses the authorize URL and calls act with the state and the
// listener's URL.
func newFixture(t *testing.T, act func(t *testing.T, authz *url.URL, state, listener string)) *fixture {
	t.Helper()
	f := &fixture{out: &bytes.Buffer{}, path: filepath.Join(t.TempDir(), "hevy", "token.json")}
	f.cfg = config{
		ClientID: "fake-client-id", AuthURL: "https://auth.example.test", TokenFile: f.path,
		Timeout: 10 * time.Second, Out: f.out,
		Open: func(u string) error {
			authz, err := url.Parse(u)
			if err != nil {
				t.Error(err)
				return err
			}
			state := authz.Query().Get("state")
			_, port, ok := strings.Cut(state, ".")
			if !ok {
				t.Errorf("state %q has no port", state)
			}
			go act(t, authz, state, "http://127.0.0.1:"+port+"/")
			return nil
		},
	}
	return f
}

func form(state string, kv ...string) url.Values {
	v := url.Values{"state": {state}}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

var goodTokens = []string{
	"access_token", "fake-access-token-value", "refresh_token", "fake-refresh-token-value",
	"expires_in", "3600", "user_id", "fake-user-id", "username", "fake_user",
}

func TestLoginWritesTokenFile(t *testing.T) {
	var authz *url.URL
	f := newFixture(t, func(t *testing.T, a *url.URL, state, listener string) {
		authz = a
		resp, err := http.PostForm(listener, form(state, goodTokens...))
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("listener answered %d", resp.StatusCode)
		}
	})
	res, err := login(context.Background(), f.cfg)
	if err != nil || res.Username != "fake_user" {
		t.Fatalf("res=%v err=%v", res, err)
	}
	tf, err := hevy.ReadTokenFile(f.path) // also checks mode 0600
	if err != nil {
		t.Fatal(err)
	}
	if tf.AccessToken != "fake-access-token-value" || tf.RefreshToken != "fake-refresh-token-value" || tf.UserID != "fake-user-id" {
		t.Fatalf("token file %+v", tf)
	}
	if left := time.Until(tf.ExpiresAt); left < 59*time.Minute || left > 61*time.Minute {
		t.Fatalf("expires_at %v", tf.ExpiresAt)
	}
	st, _ := os.Stat(f.path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	// The authorize URL: Hevy's endpoint, our client id, the worker callback
	// as redirect_uri, a random state with a port. No secret of any kind.
	q := authz.Query()
	if authz.Host != "hevy.com" || authz.Path != "/oauth/authorize" ||
		q.Get("client_id") != "fake-client-id" || q.Get("redirect_uri") != "https://auth.example.test/callback" {
		t.Fatalf("authorize URL %s", authz)
	}
	if nonce, _, _ := strings.Cut(q.Get("state"), "."); len(nonce) < 43 {
		t.Fatalf("state nonce too short: %q", nonce)
	}
	// Tokens are never printed.
	for _, secret := range []string{"fake-access-token-value", "fake-refresh-token-value"} {
		if strings.Contains(f.out.String(), secret) {
			t.Fatal("tokens were printed")
		}
	}
}

func TestLoginRejectsBadStateAndKeepsWaiting(t *testing.T) {
	var fx *fixture
	f := newFixture(t, func(t *testing.T, _ *url.URL, state, listener string) {
		resp, err := http.PostForm(listener, form("wrong."+strings.Split(state, ".")[1], goodTokens...))
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Errorf("bad state got %d, want 400", resp.StatusCode)
		}
		if _, err := os.Stat(fx.path); err == nil {
			t.Error("token file written for a bad state")
		}
		resp, err = http.PostForm(listener, form(state, goodTokens...))
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
	})
	fx = f
	if _, err := login(context.Background(), f.cfg); err != nil {
		t.Fatal(err)
	}
}

func TestLoginRejectsWrongHostAndMethod(t *testing.T) {
	f := newFixture(t, func(t *testing.T, _ *url.URL, state, listener string) {
		// DNS-rebinding style: right socket, wrong Host header.
		req, _ := http.NewRequest("POST", listener, strings.NewReader(form(state, goodTokens...).Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Host = "evil.example.test"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("wrong Host got %d", resp.StatusCode)
		}
		// A GET with the state in the URL must not complete the login.
		resp, err = http.Get(listener + "?" + form(state, goodTokens...).Encode())
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 405 {
			t.Errorf("GET got %d", resp.StatusCode)
		}
		resp, _ = http.PostForm(listener, form(state, goodTokens...))
		resp.Body.Close()
	})
	if _, err := login(context.Background(), f.cfg); err != nil {
		t.Fatal(err)
	}
}

func TestLoginReportsDeniedAccess(t *testing.T) {
	f := newFixture(t, func(t *testing.T, _ *url.URL, state, listener string) {
		resp, err := http.PostForm(listener, form(state, "error", "access_denied"))
		if err == nil {
			resp.Body.Close()
		}
	})
	_, err := login(context.Background(), f.cfg)
	if err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("err=%v", err)
	}
	if _, statErr := os.Stat(f.path); statErr == nil {
		t.Fatal("token file written after a denied sign-in")
	}
}

func TestLoginTimesOut(t *testing.T) {
	f := newFixture(t, func(*testing.T, *url.URL, string, string) {})
	f.cfg.Timeout = 200 * time.Millisecond
	if _, err := login(context.Background(), f.cfg); err == nil || !strings.Contains(err.Error(), "gave up") {
		t.Fatalf("err=%v", err)
	}
}

func TestLoginPrintsURLWhenBrowserFails(t *testing.T) {
	f := newFixture(t, func(*testing.T, *url.URL, string, string) {})
	f.cfg.Open = func(string) error { return errNoBrowser }
	f.cfg.Timeout = 100 * time.Millisecond
	_, _ = login(context.Background(), f.cfg)
	if !strings.Contains(f.out.String(), "https://hevy.com/oauth/authorize?client_id=fake-client-id") {
		t.Fatalf("URL not printed: %q", f.out.String())
	}
}

func TestLoginConfigErrors(t *testing.T) {
	base := config{ClientID: "x", AuthURL: "https://a.example.test", TokenFile: "/x", Timeout: time.Second, Open: func(string) error { return nil }}
	for name, mut := range map[string]func(*config){
		"no client id":  func(c *config) { c.ClientID = "" },
		"no auth url":   func(c *config) { c.AuthURL = "" },
		"http auth url": func(c *config) { c.AuthURL = "http://auth.example.test" },
	} {
		c := base
		mut(&c)
		if _, err := login(context.Background(), c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
