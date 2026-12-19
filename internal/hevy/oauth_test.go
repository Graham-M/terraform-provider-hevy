package hevy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// All token values here are fake.

func seedToken(t *testing.T, w *fakehevy.AuthWorker, path string, expiresIn time.Duration) hevy.TokenFile {
	t.Helper()
	tf := hevy.TokenFile{
		AccessToken: "fake-access-seed", RefreshToken: "fake-refresh-seed",
		ExpiresAt: time.Now().Add(expiresIn).UTC().Truncate(time.Second),
		UserID:    "11111111-2222-3333-4444-555555555555", Username: "fake_user",
	}
	w.Seed(tf.AccessToken, tf.RefreshToken)
	if err := hevy.WriteTokenFile(path, tf); err != nil {
		t.Fatal(err)
	}
	return tf
}

func tokenPath(t *testing.T) string { return filepath.Join(t.TempDir(), "hevy", "token.json") }

func TestTokenFreshIsNotRefreshed(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	p := tokenPath(t)
	seedToken(t, w, p, 30*time.Minute)
	got, err := hevy.NewTokenSource(p, w.URL, nil).Token(context.Background())
	if err != nil || got != "fake-access-seed" || w.Refreshes() != 0 {
		t.Fatalf("token=%q err=%v refreshes=%d", got, err, w.Refreshes())
	}
}

func TestTokenRefreshedWithinFiveMinutes(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	p := tokenPath(t)
	old := seedToken(t, w, p, 4*time.Minute)
	got, err := hevy.NewTokenSource(p, w.URL, nil).Token(context.Background())
	if err != nil || got != "fake-access-1" || w.Refreshes() != 1 {
		t.Fatalf("token=%q err=%v refreshes=%d", got, err, w.Refreshes())
	}
	tf, err := hevy.ReadTokenFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if tf.AccessToken != got || tf.RefreshToken != "fake-refresh-1" {
		t.Fatalf("file not updated: %+v", tf)
	}
	if tf.UserID != old.UserID || tf.Username != old.Username {
		t.Fatalf("user_id/username lost: %+v", tf)
	}
	if left := time.Until(tf.ExpiresAt); left < 55*time.Minute || left > 61*time.Minute {
		t.Fatalf("expires_at %v is not ~1h away", tf.ExpiresAt)
	}
}

func TestTokenRefreshedWhenExpired(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	p := tokenPath(t)
	seedToken(t, w, p, -time.Hour)
	if _, err := hevy.NewTokenSource(p, w.URL, nil).Token(context.Background()); err != nil || w.Refreshes() != 1 {
		t.Fatalf("err=%v refreshes=%d", err, w.Refreshes())
	}
}

// Separate TokenSources in one process share nothing but the lock file, like
// separate provider processes do.
func TestConcurrentGoroutinesRefreshOnce(t *testing.T) {
	const n = 24
	w := fakehevy.NewAuthWorker(t, 150*time.Millisecond)
	p := tokenPath(t)
	seedToken(t, w, p, time.Minute)
	var wg sync.WaitGroup
	toks := make([]string, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			toks[i], errs[i] = hevy.NewTokenSource(p, w.URL, nil).Token(context.Background())
		}()
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil || toks[i] != "fake-access-1" {
			t.Fatalf("goroutine %d: token=%q err=%v", i, toks[i], errs[i])
		}
	}
	if w.Refreshes() != 1 || w.Rejected() != 0 {
		t.Fatalf("refreshes=%d rejected=%d, want 1 and 0", w.Refreshes(), w.Rejected())
	}
}

const childEnv = "HEVY_TEST_TOKEN_CHILD"

// TestHelperTokenProcess is the body of the child processes started by
// TestConcurrentProcessesRefreshOnce. It does nothing in a normal test run.
func TestHelperTokenProcess(t *testing.T) {
	spec := os.Getenv(childEnv)
	if spec == "" {
		t.Skip("helper process only")
	}
	path, url, _ := strings.Cut(spec, "|")
	tok, err := hevy.NewTokenSource(path, url, nil).Token(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "child error:", err)
		os.Exit(3)
	}
	fmt.Println("TOKEN=" + tok)
}

func TestConcurrentProcessesRefreshOnce(t *testing.T) {
	const n = 8
	w := fakehevy.NewAuthWorker(t, 300*time.Millisecond)
	p := tokenPath(t)
	seedToken(t, w, p, time.Minute)
	var wg sync.WaitGroup
	outs := make([]string, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestHelperTokenProcess$", "-test.count=1")
			cmd.Env = append(os.Environ(), childEnv+"="+p+"|"+w.URL)
			var out, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &stderr
			if err := cmd.Run(); err != nil {
				errs[i] = fmt.Errorf("%w: %s", err, stderr.String())
			}
			outs[i] = out.String()
		}()
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("process %d: %v", i, errs[i])
		}
		if !strings.Contains(outs[i], "TOKEN=fake-access-1\n") {
			t.Fatalf("process %d output %q", i, outs[i])
		}
	}
	if w.Refreshes() != 1 || w.Rejected() != 0 {
		t.Fatalf("refreshes=%d rejected=%d, want 1 and 0", w.Refreshes(), w.Rejected())
	}
}

func TestTokenFilePermissions(t *testing.T) {
	p := tokenPath(t)
	tf := hevy.TokenFile{AccessToken: "fake-a", RefreshToken: "fake-r", ExpiresAt: time.Now().Add(time.Hour)}
	if err := hevy.WriteTokenFile(p, tf); err != nil {
		t.Fatal(err)
	}
	// Overwriting must keep 0600 too.
	if err := hevy.WriteTokenFile(p, tf); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v, want 0600", st.Mode().Perm(), err)
	}
	dst, _ := os.Stat(filepath.Dir(p))
	if dst.Mode().Perm() != 0o700 {
		t.Fatalf("created directory mode %v, want 0700", dst.Mode().Perm())
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = hevy.NewTokenSource(p, "", nil).Token(context.Background())
	if err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a world-readable token file must be refused, got %v", err)
	}
	if strings.Contains(err.Error(), "fake-a") {
		t.Fatal("error leaks a token")
	}
}

func TestLockFileIsPrivate(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	p := tokenPath(t)
	seedToken(t, w, p, time.Minute)
	if _, err := hevy.NewTokenSource(p, w.URL, nil).Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p + ".lock")
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("lock file: %v %v", st, err)
	}
}

// A reader racing many writers must always see a complete, valid file, and
// no temp files may be left behind.
func TestWriteIsAtomic(t *testing.T) {
	p := tokenPath(t)
	mk := func(i int) hevy.TokenFile {
		return hevy.TokenFile{
			AccessToken:  fmt.Sprintf("fake-access-%d-%s", i, strings.Repeat("x", 4000)),
			RefreshToken: fmt.Sprintf("fake-refresh-%d", i),
			ExpiresAt:    time.Now().Add(time.Hour),
		}
	}
	if err := hevy.WriteTokenFile(p, mk(0)); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var rd sync.WaitGroup
	rd.Add(1)
	var readErr error
	reads := 0
	go func() {
		defer rd.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := hevy.ReadTokenFile(p); err != nil {
				readErr = err
				return
			}
			reads++
		}
	}()
	for i := 1; i <= 300; i++ {
		if err := hevy.WriteTokenFile(p, mk(i)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	rd.Wait()
	if readErr != nil {
		t.Fatalf("reader saw a bad file after %d reads: %v", reads, readErr)
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}
}

func TestWriteThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	link := filepath.Join(dir, "link.json")
	tf := hevy.TokenFile{AccessToken: "fake-a", RefreshToken: "fake-r", ExpiresAt: time.Now().Add(time.Hour)}
	if err := hevy.WriteTokenFile(real, tf); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	tf.AccessToken = "fake-b"
	if err := hevy.WriteTokenFile(link, tf); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink was replaced by a regular file")
	}
	if got, _ := hevy.ReadTokenFile(real); got.AccessToken != "fake-b" {
		t.Fatalf("real file not updated: %+v", got)
	}
}

func TestRefreshFailureNeverLeaksTokens(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	p := tokenPath(t)
	seedToken(t, w, p, -time.Minute)
	// Burn the refresh token behind the file's back: Hevy's single-use rule.
	body := strings.NewReader(`{"refresh_token":"fake-refresh-seed"}`)
	if r, err := http.Post(w.URL+"/refresh", "application/json", body); err != nil {
		t.Fatal(err)
	} else {
		_ = r.Body.Close()
	}
	_, err := hevy.NewTokenSource(p, w.URL, nil).Token(context.Background())
	if !errors.Is(err, hevy.ErrReauthRequired) {
		t.Fatalf("want ErrReauthRequired, got %v", err)
	}
	if !strings.Contains(err.Error(), "invalid_grant") || strings.Contains(err.Error(), "fake-refresh-seed") {
		t.Fatalf("error text wrong: %v", err)
	}
	// The file must be untouched on failure.
	if tf, _ := hevy.ReadTokenFile(p); tf.RefreshToken != "fake-refresh-seed" {
		t.Fatalf("file changed on a failed refresh: %+v", tf)
	}
}

func TestAuthURLMustBeHTTPSOrLoopback(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	for _, u := range []string{"", "http://auth.example.com", "ftp://127.0.0.1", "not a url"} {
		p := tokenPath(t)
		seedToken(t, w, p, -time.Minute)
		if _, err := hevy.NewTokenSource(p, u, nil).Token(context.Background()); err == nil {
			t.Errorf("auth_url %q accepted", u)
		}
	}
	if w.Refreshes() != 0 {
		t.Fatal("a refresh token was sent to a bad URL")
	}
}

func newOAuthClient(t *testing.T, f *fakehevy.Server, ts *hevy.TokenSource) *hevy.Client {
	t.Helper()
	c, err := hevy.New(hevy.Options{BaseURL: f.URL, TokenSource: ts,
		Retry: hevy.RetryPolicy{Sleep: func(context.Context, time.Duration) error { return nil }}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOAuthClientSendsBearer(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	f := fakehevy.New(t, fakehevy.WithBearer(w.ValidAccess))
	p := tokenPath(t)
	seedToken(t, w, p, 30*time.Minute)
	u, err := newOAuthClient(t, f, hevy.NewTokenSource(p, w.URL, nil)).UserInfo(context.Background())
	if err != nil || u.Username == "" {
		t.Fatalf("user=%+v err=%v", u, err)
	}
	if rs := f.Requests(); len(rs) != 1 || rs[0].APIKey != "" {
		t.Fatalf("requests %+v", rs)
	}
}

func Test401RefreshesOnceAndRetries(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	f := fakehevy.New(t, fakehevy.WithBearer(w.ValidAccess))
	p := tokenPath(t)
	seedToken(t, w, p, 30*time.Minute)
	c := newOAuthClient(t, f, hevy.NewTokenSource(p, w.URL, nil))
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.RevokeAccess("fake-access-seed") // the server expires the token early
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatalf("request after server-side expiry: %v", err)
	}
	if w.Refreshes() != 1 {
		t.Fatalf("refreshes=%d, want 1", w.Refreshes())
	}
	if n := f.Count("GET", "/v1/user/info"); n != 3 {
		t.Fatalf("user/info requests = %d, want 3 (ok, 401, retry)", n)
	}
	// And the next call uses the new token without another refresh.
	if _, err := c.UserInfo(context.Background()); err != nil || w.Refreshes() != 1 {
		t.Fatalf("err=%v refreshes=%d", err, w.Refreshes())
	}
}

// Another process already refreshed: the 401 path must re-read the file and
// use that token instead of spending the (now rotated) refresh token.
func Test401UsesTokenAnotherProcessRefreshed(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	f := fakehevy.New(t, fakehevy.WithBearer(w.ValidAccess))
	p := tokenPath(t)
	seedToken(t, w, p, 30*time.Minute)
	a := newOAuthClient(t, f, hevy.NewTokenSource(p, w.URL, nil))
	b := newOAuthClient(t, f, hevy.NewTokenSource(p, w.URL, nil))
	if _, err := a.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.RevokeAccess("fake-access-seed")
	if _, err := a.UserInfo(context.Background()); err != nil { // a refreshes
		t.Fatal(err)
	}
	if _, err := b.UserInfo(context.Background()); err != nil { // b has the stale token cached
		t.Fatal(err)
	}
	if w.Refreshes() != 1 || w.Rejected() != 0 {
		t.Fatalf("refreshes=%d rejected=%d, want 1 and 0", w.Refreshes(), w.Rejected())
	}
}

func Test401StillFailingIsReportedAfterOneRetry(t *testing.T) {
	w := fakehevy.NewAuthWorker(t, 0)
	f := fakehevy.New(t, fakehevy.WithBearer(func(string) bool { return false }))
	p := tokenPath(t)
	seedToken(t, w, p, 30*time.Minute)
	_, err := newOAuthClient(t, f, hevy.NewTokenSource(p, w.URL, nil)).UserInfo(context.Background())
	var ae *hevy.APIError
	if !errors.As(err, &ae) || ae.StatusCode != 401 {
		t.Fatalf("want a 401 APIError, got %v", err)
	}
	if n := f.Count("GET", "/v1/user/info"); n != 2 || w.Refreshes() != 1 {
		t.Fatalf("requests=%d refreshes=%d, want exactly one retry after one refresh", n, w.Refreshes())
	}
}

func TestTokenFileJSONShape(t *testing.T) {
	p := tokenPath(t)
	tf := hevy.TokenFile{AccessToken: "fake-a", RefreshToken: "fake-r", ExpiresAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), UserID: "u", Username: "n"}
	if err := hevy.WriteTokenFile(p, tf); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"access_token", "refresh_token", "expires_at", "user_id", "username"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	if m["expires_at"] != "2030-01-02T03:04:05Z" || len(m) != 5 {
		t.Errorf("unexpected shape %v", m)
	}
}
