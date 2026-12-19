package hevy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// RefreshMargin is how close to expiry an access token may get before it is
// refreshed. Hevy access tokens last one hour.
const RefreshMargin = 5 * time.Minute

// defaultAccessTTL is assumed when the auth worker omits expires_in.
const defaultAccessTTL = time.Hour

// maxResponseBody bounds every response body read in this file.
const maxResponseBody = 1 << 20

// ErrReauthRequired wraps refresh failures that only a fresh `hevy-login`
// can fix (the refresh token was rejected, or the token file is unusable).
var ErrReauthRequired = errors.New("run hevy-login again")

// TokenFile is the on-disk OAuth token cache written by hevy-login and
// rewritten by the provider on every refresh. It is a secret: mode 0600.
type TokenFile struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UserID       string    `json:"user_id"`
	Username     string    `json:"username"`
}

// Valid reports whether the access token has more than margin left at now.
func (t TokenFile) Valid(now time.Time, margin time.Duration) bool {
	return t.AccessToken != "" && t.ExpiresAt.Sub(now) > margin
}

// DefaultTokenPath is ~/.config/hevy/token.json.
func DefaultTokenPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("hevy: cannot find the home directory for the default token file: %w", err)
	}
	return filepath.Join(home, ".config", "hevy", "token.json"), nil
}

// ReadTokenFile reads and validates a token file. On Unix it refuses a file
// that group or others can read.
func ReadTokenFile(path string) (TokenFile, error) {
	var tf TokenFile
	f, err := os.Open(path)
	if err != nil {
		return tf, fmt.Errorf("hevy: cannot read token file %s: %w (%w)", path, err, ErrReauthRequired)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return tf, fmt.Errorf("hevy: cannot stat token file %s: %w", path, err)
	}
	if err := checkTokenPerms(path, info); err != nil {
		return tf, err
	}
	dec := json.NewDecoder(io.LimitReader(f, maxResponseBody))
	if err := dec.Decode(&tf); err != nil {
		return TokenFile{}, fmt.Errorf("hevy: token file %s is not valid JSON (%w)", path, ErrReauthRequired)
	}
	if tf.AccessToken == "" || tf.RefreshToken == "" {
		return TokenFile{}, fmt.Errorf("hevy: token file %s has no access_token or refresh_token (%w)", path, ErrReauthRequired)
	}
	return tf, nil
}

// WriteTokenFile writes tf atomically with mode 0600: a temp file in the same
// directory is written and fsynced, then renamed over path, so a reader (or a
// crash) sees either the old file or the new one, never a partial one. A
// symlinked path is written through, not replaced.
func WriteTokenFile(path string, tf TokenFile) error {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("hevy: create token directory: %w", err)
	}
	data, err := json.MarshalIndent(tf, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".token-*.tmp")
	if err != nil {
		return fmt.Errorf("hevy: create temp token file: %w", err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && !isWindows {
		return fmt.Errorf("hevy: chmod temp token file: %w", err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("hevy: write temp token file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("hevy: fsync temp token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("hevy: close temp token file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("hevy: replace token file: %w", err)
	}
	ok = true
	syncDir(dir)
	return nil
}

// TokenSource hands out a valid OAuth access token from a shared token file.
//
// Hevy refresh tokens are single use, and terragrunt starts many provider
// processes at once, so every read-check-refresh-write cycle runs under an
// exclusive flock on a sidecar lock file (path + ".lock"): exactly one
// process refreshes and the rest pick up its result from the file.
type TokenSource struct {
	// Path is the token file. AuthURL is the auth worker's base URL; refresh
	// POSTs to AuthURL + "/refresh".
	Path    string
	AuthURL string
	// HTTPClient defaults to a client with a 30s timeout. Now is for tests.
	HTTPClient api.HttpRequestDoer
	Now        func() time.Time

	mu     sync.Mutex
	cached TokenFile
}

// NewTokenSource builds a TokenSource.
func NewTokenSource(path, authURL string, client api.HttpRequestDoer) *TokenSource {
	return &TokenSource{Path: path, AuthURL: authURL, HTTPClient: client}
}

func (ts *TokenSource) now() time.Time {
	if ts.Now != nil {
		return ts.Now()
	}
	return time.Now()
}

// Token returns an access token with more than RefreshMargin left,
// refreshing it first if needed.
func (ts *TokenSource) Token(ctx context.Context) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.cached.Valid(ts.now(), RefreshMargin) {
		return ts.cached.AccessToken, nil
	}
	unlock, err := lockFile(ctx, ts.Path+".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	cur, err := ReadTokenFile(ts.Path)
	if err != nil {
		return "", err
	}
	if !cur.Valid(ts.now(), RefreshMargin) {
		if cur, err = ts.refresh(ctx, cur); err != nil {
			return "", err
		}
	}
	ts.cached = cur
	return cur.AccessToken, nil
}

// Refresh is the 401 path: rejected is the access token the server refused.
// Under the lock the file is re-read first, because another process may have
// refreshed already; only if the file still holds the rejected token is the
// refresh token used.
func (ts *TokenSource) Refresh(ctx context.Context, rejected string) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	unlock, err := lockFile(ctx, ts.Path+".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	cur, err := ReadTokenFile(ts.Path)
	if err != nil {
		return "", err
	}
	if cur.AccessToken == rejected || !cur.Valid(ts.now(), 0) {
		if cur, err = ts.refresh(ctx, cur); err != nil {
			return "", err
		}
	}
	ts.cached = cur
	return cur.AccessToken, nil
}

// Authorize is a request editor that sets the Bearer header.
func (ts *TokenSource) Authorize(ctx context.Context, req *http.Request) error {
	tok, err := ts.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

type refreshResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

var safeErrCode = regexp.MustCompile(`^[a-z_]{1,64}$`)

// refresh exchanges cur.RefreshToken at the auth worker and persists the
// result. The caller holds the file lock. The new refresh token is written
// before anything else uses the new access token.
func (ts *TokenSource) refresh(ctx context.Context, cur TokenFile) (TokenFile, error) {
	endpoint, err := refreshEndpoint(ts.AuthURL)
	if err != nil {
		return cur, err
	}
	body, _ := json.Marshal(map[string]string{"refresh_token": cur.RefreshToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return cur, fmt.Errorf("hevy: build refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := ts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return cur, fmt.Errorf("hevy: refresh token request to the auth worker failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if resp.StatusCode != http.StatusOK {
		// Never echo the body: it is the worker's or Hevy's, and could carry
		// anything. Only a short lowercase error code is quoted.
		detail := ""
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && safeErrCode.MatchString(e.Error) {
			detail = " (" + e.Error + ")"
		}
		msg := fmt.Sprintf("hevy: auth worker refused the token refresh: HTTP %d%s", resp.StatusCode, detail)
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			return cur, fmt.Errorf("%s (%w)", msg, ErrReauthRequired)
		}
		return cur, errors.New(msg)
	}
	var rr refreshResponse
	if err := json.Unmarshal(raw, &rr); err != nil || rr.AccessToken == "" || rr.RefreshToken == "" {
		return cur, errors.New("hevy: auth worker returned a malformed refresh response (need access_token and refresh_token)")
	}
	ttl := time.Duration(rr.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = defaultAccessTTL
	}
	next := TokenFile{
		AccessToken:  rr.AccessToken,
		RefreshToken: rr.RefreshToken,
		ExpiresAt:    ts.now().Add(ttl).UTC().Truncate(time.Second),
		UserID:       cur.UserID, // refresh responses do not repeat them
		Username:     cur.Username,
	}
	if err := WriteTokenFile(ts.Path, next); err != nil {
		return cur, fmt.Errorf("%w: the refresh token was used but could not be saved, so you must run hevy-login again", err)
	}
	return next, nil
}

// refreshEndpoint validates the auth worker URL. The refresh token goes
// there, so plain http is only accepted for loopback (tests, wrangler dev).
func refreshEndpoint(base string) (string, error) {
	if base == "" {
		return "", errors.New("hevy: the OAuth access token needs refreshing but auth_url (HEVY_AUTH_URL) is not set")
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("hevy: invalid auth_url %q", base)
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return "", errors.New("hevy: auth_url must be https (http is only allowed for localhost)")
		}
	}
	return strings.TrimRight(base, "/") + "/refresh", nil
}

// reauthDoer retries a request once, with a refreshed token, after a 401.
type reauthDoer struct {
	next api.HttpRequestDoer
	ts   *TokenSource
}

func (d *reauthDoer) Do(req *http.Request) (*http.Response, error) {
	resp, err := d.next.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}
	replayable := req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
	if !replayable {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBody))
	_ = resp.Body.Close()
	rejected := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	tok, err := d.ts.Refresh(req.Context(), rejected)
	if err != nil {
		return nil, fmt.Errorf("hevy: request was rejected with 401 and the token refresh failed: %w", err)
	}
	r2 := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if r2.Body, err = req.GetBody(); err != nil {
			return nil, err
		}
	}
	r2.Header.Set("Authorization", "Bearer "+tok)
	return d.next.Do(r2)
}
