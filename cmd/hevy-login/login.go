package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// authorizeURL is Hevy's authorize endpoint (https://developers.hevy.com/authentication).
const authorizeURL = "https://hevy.com/oauth/authorize"

var errNoBrowser = errors.New("browser launch disabled")

type config struct {
	ClientID  string
	AuthURL   string // auth worker base URL
	TokenFile string
	Timeout   time.Duration
	// Open shows the authorize URL to the user. When it fails the URL is
	// printed to Out instead.
	Open func(url string) error
	Out  io.Writer
	// Now is for tests.
	Now func() time.Time
}

type result struct{ Username string }

// login runs the flow: listen on 127.0.0.1, send the user to Hevy, wait for
// the auth worker's page to POST the tokens to the listener, check state,
// write the token file.
func login(ctx context.Context, c config) (*result, error) {
	if c.ClientID == "" {
		return nil, errors.New("client ID is required (--client-id or HEVY_CLIENT_ID); it is the public one from your Hevy OAuth app")
	}
	base, err := url.Parse(c.AuthURL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && !isLoopbackHost(base.Hostname())) || base.Scheme == "" {
		return nil, errors.New("auth URL is required and must be https (--auth-url or HEVY_AUTH_URL)")
	}
	if c.Now == nil {
		c.Now = time.Now
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("cannot open a localhost listener: %w", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	nonce, err := randomToken()
	if err != nil {
		return nil, err
	}
	// The state travels through Hevy and back to the worker, which uses the
	// port to know where on this machine to hand the tokens, and returns the
	// nonce to us so we can tell the redirect is ours.
	state := nonce + "." + strconv.Itoa(port)

	redirect := strings.TrimRight(c.AuthURL, "/") + "/callback"
	q := url.Values{"client_id": {c.ClientID}, "redirect_uri": {redirect}, "state": {state}}
	authz := authorizeURL + "?" + q.Encode()

	got := make(chan callback, 1)
	srv := &http.Server{
		Handler:           handler(state, port, got),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	if err := c.Open(authz); err != nil {
		if c.Out != nil {
			fmt.Fprintf(c.Out, "Open this URL in your browser to sign in to Hevy:\n\n  %s\n\n", authz)
		}
	} else if c.Out != nil {
		fmt.Fprintln(c.Out, "Opened your browser to sign in to Hevy. Waiting for you to approve...")
	}

	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("gave up waiting for the sign-in: %w", ctx.Err())
	case cb := <-got:
		if cb.Error != "" {
			return nil, fmt.Errorf("Hevy or the auth worker reported an error: %s", cb.Error)
		}
		exp, err := strconv.ParseInt(cb.ExpiresIn, 10, 64)
		if err != nil || exp <= 0 {
			exp = int64(time.Hour / time.Second)
		}
		tf := hevy.TokenFile{
			AccessToken: cb.AccessToken, RefreshToken: cb.RefreshToken,
			ExpiresAt: c.Now().Add(time.Duration(exp) * time.Second).UTC().Truncate(time.Second),
			UserID:    cb.UserID, Username: cb.Username,
		}
		if err := hevy.WriteTokenFile(c.TokenFile, tf); err != nil {
			return nil, err
		}
		return &result{Username: cb.Username}, nil
	}
}

type callback struct {
	AccessToken, RefreshToken, ExpiresIn, UserID, Username, Error string
}

// maxBody bounds the POST body from the worker's page.
const maxBody = 64 << 10

// handler accepts the worker page's one POST to http://127.0.0.1:<port>/.
// Anything with the wrong Host (DNS rebinding), method or state is refused
// and does not end the wait.
func handler(state string, port int, got chan<- callback) http.Handler {
	wantHost := "127.0.0.1:" + strconv.Itoa(port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != wantHost || r.URL.Path != "/" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "hevy-login is waiting for the sign-in to finish in your browser.", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("state")), []byte(state)) != 1 {
			http.Error(w, "state mismatch: this sign-in was not started by this hevy-login run", http.StatusBadRequest)
			return
		}
		cb := callback{
			AccessToken: r.PostForm.Get("access_token"), RefreshToken: r.PostForm.Get("refresh_token"),
			ExpiresIn: r.PostForm.Get("expires_in"), UserID: r.PostForm.Get("user_id"),
			Username: r.PostForm.Get("username"), Error: safeError(r.PostForm.Get("error")),
		}
		if cb.Error == "" && (cb.AccessToken == "" || cb.RefreshToken == "") {
			http.Error(w, "missing tokens", http.StatusBadRequest)
			return
		}
		select {
		case got <- cb:
		default: // a result was already delivered
			http.Error(w, "already completed", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		msg := "Signed in. You can close this tab and go back to the terminal."
		if cb.Error != "" {
			msg = "Sign-in failed (" + cb.Error + "). Go back to the terminal."
		}
		fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>hevy-login</title><body style=\"font:16px system-ui;margin:3em\"><p>%s</p>", msg)
	})
}

// safeError keeps only a short error code, so nothing odd is echoed.
func safeError(s string) string {
	if len(s) > 64 {
		return "invalid_error"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return "invalid_error"
		}
	}
	return s
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// openBrowser opens u with the platform's opener. u is passed as a single
// argument, never through a shell.
func openBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
