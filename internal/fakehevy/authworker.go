package fakehevy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// AuthWorker is a fake of auth-worker's /refresh endpoint with Hevy's
// semantics: every refresh token works exactly once, and presenting a used
// (or unknown) one is an error. All token values are fake.
type AuthWorker struct {
	// URL is the base URL to hand to the provider as auth_url.
	URL string

	http *httptest.Server

	mu        sync.Mutex
	live      map[string]bool // refresh tokens that have not been used
	access    map[string]bool // access tokens the API accepts
	n         int
	refreshes int
	rejected  int
	delay     time.Duration
	expiresIn int
}

// NewAuthWorker starts a fake auth worker and registers cleanup with t.
// delay is added to every refresh, to widen race windows in tests.
func NewAuthWorker(t testing.TB, delay time.Duration) *AuthWorker {
	t.Helper()
	w := &AuthWorker{live: map[string]bool{}, access: map[string]bool{}, delay: delay, expiresIn: 3600}
	mux := http.NewServeMux()
	mux.HandleFunc("/refresh", w.refresh)
	w.http = httptest.NewServer(mux)
	w.URL = w.http.URL
	t.Cleanup(w.http.Close)
	return w
}

// Seed registers an access/refresh pair as live (what hevy-login would have
// written to the token file).
func (w *AuthWorker) Seed(access, refresh string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.access[access] = true
	w.live[refresh] = true
}

// ValidAccess is for WithBearer.
func (w *AuthWorker) ValidAccess(tok string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.access[tok]
}

// RevokeAccess makes the API answer 401 to tok (simulates server-side expiry).
func (w *AuthWorker) RevokeAccess(tok string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.access, tok)
}

// Refreshes is the number of successful refreshes; Rejected the number of
// refresh attempts with a used or unknown token.
func (w *AuthWorker) Refreshes() int { w.mu.Lock(); defer w.mu.Unlock(); return w.refreshes }

// Rejected: see Refreshes.
func (w *AuthWorker) Rejected() int { w.mu.Lock(); defer w.mu.Unlock(); return w.rejected }

func (w *AuthWorker) refresh(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(rw, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.RefreshToken == "" {
		writeError(rw, http.StatusBadRequest, "invalid_request")
		return
	}
	w.mu.Lock()
	if !w.live[in.RefreshToken] {
		w.rejected++
		w.mu.Unlock()
		writeError(rw, http.StatusBadRequest, "invalid_grant")
		return
	}
	delete(w.live, in.RefreshToken)
	w.n++
	n, delay := w.n, w.delay
	acc, ref := fmt.Sprintf("fake-access-%d", n), fmt.Sprintf("fake-refresh-%d", n)
	w.access[acc] = true
	w.live[ref] = true
	w.refreshes++
	w.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	writeJSON(rw, http.StatusOK, map[string]any{
		"access_token": acc, "token_type": "Bearer", "expires_in": w.expiresIn, "refresh_token": ref,
	})
}
