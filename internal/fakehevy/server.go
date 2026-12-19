// Package fakehevy is an in-memory fake of the Hevy public API for tests.
//
// It is an httptest server, so tests never touch api.hevyapp.com. Endpoints
// are added in per-area files (user.go, templates.go, ...) that register
// themselves in routes(). Later milestones add routines and
// body measurements here, and must reproduce the real API's
// semantics:
//
//   - routines (list, POST, GET, PUT; PUT replaces the whole routine),
//     routine folders, custom exercise templates and body
//     measurements can never be deleted (no DELETE route at all, so a
//     DELETE gets 405 like the real thing);
//   - routine folders cannot be updated (no PUT route);
//   - pinned notes have full CRUD but no single GET;
//   - POST /v1/body_measurements returns 409 if the date already exists.
package fakehevy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestAPIKey is the API key the fake accepts unless WithAPIKey says otherwise.
// It is deliberately not key-shaped.
const TestAPIKey = "test-key"

// Server is a running fake Hevy API.
type Server struct {
	// URL is the base URL to hand to the provider (as base_url).
	URL string

	http *httptest.Server
	mux  *http.ServeMux

	mu            sync.Mutex
	apiKey        string
	bearerOK      func(string) bool
	user          User
	templates     []Template
	notes         []PinnedNote
	folders       []Folder
	routines      []Routine
	measurements  map[string]BodyMeasurement
	history       map[string][]HistoryEntry
	nextCustom    int
	stringIDs     bool
	customLimit   int
	nextNote      int
	nextFolder    int
	nextRoutine   int
	routineWrites int
	routineQuirks bool
	requests      []Request
	faults        []fault
}

// Request records one request the server saw.
type Request struct {
	Method string
	Path   string
	Query  string
	// UserAgent and APIKey are the request's User-Agent and api-key headers.
	UserAgent string
	APIKey    string
}

// Option configures a Server.
type Option func(*Server)

// WithAPIKey sets the key the server accepts in the api-key header.
func WithAPIKey(k string) Option { return func(s *Server) { s.apiKey = k } }

// WithBearer makes the server also accept "Authorization: Bearer <t>" when
// ok(t) is true (OAuth tests; see AuthWorker.ValidAccess).
func WithBearer(ok func(string) bool) Option { return func(s *Server) { s.bearerOK = ok } }

// WithStringTemplateIDs makes POST /v1/exercise_templates answer {"id": "<id>"}
// (a JSON string) instead of the documented integer, to exercise both.
func WithStringTemplateIDs() Option { return func(s *Server) { s.stringIDs = true } }

// WithCustomExerciseLimit makes POST /v1/exercise_templates answer 403
// (exceeds-custom-exercise-limit) once n custom templates exist (free
// accounts: 7).
func WithCustomExerciseLimit(n int) Option { return func(s *Server) { s.customLimit = n } }

// WithUser replaces the default user.
func WithUser(u User) Option { return func(s *Server) { s.user = u } }

// WithTemplates replaces the seeded exercise templates.
func WithTemplates(t []Template) Option { return func(s *Server) { s.templates = t } }

// New starts a fake and registers cleanup with t.
func New(t testing.TB, opts ...Option) *Server {
	t.Helper()
	s := &Server{
		apiKey:    TestAPIKey,
		user:      DefaultUser(),
		templates: DefaultTemplates(),
		mux:       http.NewServeMux(),
	}
	for _, o := range opts {
		o(s)
	}
	s.routes()
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.http.URL
	t.Cleanup(s.http.Close)
	return s
}

// routes registers every endpoint. Add new areas here.
func (s *Server) routes() {
	s.userRoutes()
	s.templateRoutes()
	s.pinnedNoteRoutes()
	s.folderRoutes()
	s.routineRoutes()
	s.measurementRoutes()
	s.historyRoutes()
}

// Requests returns a copy of every request seen so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Count returns how many requests matched method and path.
func (s *Server) Count(method, path string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

type fault struct {
	method, path string // path "" matches any
	status       int
	retryAfter   string
	remaining    int
}

// Fail makes the next n requests to method+path (path "" for any) answer
// with status, before auth is checked. retryAfter, if non-empty, is sent as
// a Retry-After header. Use it to exercise the client's retry handling.
func (s *Server) Fail(method, path string, status, n int, retryAfter string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = append(s.faults, fault{method, path, status, retryAfter, n})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, Request{r.Method, r.URL.Path, r.URL.RawQuery, r.UserAgent(), r.Header.Get("api-key")})
	for i := range s.faults {
		f := &s.faults[i]
		if f.remaining > 0 && f.method == r.Method && (f.path == "" || f.path == r.URL.Path) {
			f.remaining--
			ra := f.retryAfter
			st := f.status
			s.mu.Unlock()
			if ra != "" {
				w.Header().Set("Retry-After", ra)
			}
			w.WriteHeader(st)
			return
		}
	}
	key, bearerOK := s.apiKey, s.bearerOK
	s.mu.Unlock()

	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && bearerOK != nil {
		if !bearerOK(tok) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid or expired token"})
			return
		}
	} else if r.Header.Get("api-key") != key {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid API key"})
		return
	}
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// pageParams parses page and pageSize with the real API's bounds: page >= 1,
// 1 <= pageSize <= max, default def. ok is false (and a 400 written) when
// invalid.
func pageParams(w http.ResponseWriter, r *http.Request, def, max int) (page, size int, ok bool) {
	page, size = 1, def
	q := r.URL.Query()
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "Invalid page")
			return 0, 0, false
		}
		page = n
	}
	if v := q.Get("pageSize"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > max {
			writeError(w, http.StatusBadRequest, "Invalid page size")
			return 0, 0, false
		}
		size = n
	}
	return page, size, true
}

// paginate returns the slice bounds of a page and the page count.
func paginate(total, page, size int) (lo, hi, pageCount int) {
	pageCount = (total + size - 1) / size
	lo = min((page-1)*size, total)
	hi = min(lo+size, total)
	return lo, hi, pageCount
}
