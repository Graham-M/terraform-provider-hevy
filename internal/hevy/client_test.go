package hevy_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// recorder replaces real sleeping so retry tests are instant.
type recorder struct {
	mu     sync.Mutex
	sleeps []time.Duration
}

func (r *recorder) sleep(_ context.Context, d time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sleeps = append(r.sleeps, d)
	return nil
}

func newClient(t *testing.T, baseURL string, rec *recorder) *hevy.Client {
	t.Helper()
	c, err := hevy.New(hevy.Options{
		BaseURL:   baseURL,
		APIKey:    fakehevy.TestAPIKey,
		UserAgent: hevy.UserAgent("test"),
		Retry: hevy.RetryPolicy{
			MaxRetries: 3,
			BaseDelay:  time.Second,
			MaxDelay:   8 * time.Second,
			Sleep:      rec.sleep,
			Jitter:     func() float64 { return 0 }, // deterministic: lower bound
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAuthHeaderUserAgentAndBaseURL(t *testing.T) {
	var gotKey, gotUA, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotUA, gotPath = r.Header.Get("api-key"), r.UserAgent(), r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"x","username":"u","name":"n","url":"https://example.invalid/u","weight_unit":"lbs","distance_unit":"miles","is_pro":true}}`)
	}))
	defer srv.Close()
	c, err := hevy.New(hevy.Options{BaseURL: srv.URL + "/", APIKey: "test-key", UserAgent: hevy.UserAgent("1.2.3")})
	if err != nil {
		t.Fatal(err)
	}
	u, err := c.UserInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "test-key" {
		t.Errorf("api-key header = %q", gotKey)
	}
	if gotUA != "terraform-provider-hevy/1.2.3" {
		t.Errorf("user agent = %q", gotUA)
	}
	if gotPath != "/v1/user/info" {
		t.Errorf("path = %q (trailing slash in base URL should be tolerated)", gotPath)
	}
	if u.Username != "u" || u.WeightUnit != "lbs" || u.DistanceUnit != "miles" || !u.IsPro {
		t.Errorf("user = %+v", u)
	}
}

func TestNewRequiresCredentials(t *testing.T) {
	if _, err := hevy.New(hevy.Options{}); err == nil {
		t.Fatal("expected error without api key")
	}
}

func TestWrongKeyIsAPIError(t *testing.T) {
	f := fakehevy.New(t)
	c, _ := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: "wrong-key"})
	_, err := c.UserInfo(context.Background())
	var ae *hevy.APIError
	if !errors.As(err, &ae) || ae.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401 APIError, got %v", err)
	}
}

func TestPaginationFetchesEveryPage(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithTemplates(fakehevy.ManyTemplates(250)))
	c := newClient(t, f.URL, &recorder{})
	all, err := c.ListExerciseTemplates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 250 {
		t.Fatalf("got %d templates, want 250", len(all))
	}
	if n := f.Count("GET", "/v1/exercise_templates"); n != 3 {
		t.Errorf("made %d list requests, want 3 (100+100+50)", n)
	}
	seen := map[string]bool{}
	for _, tpl := range all {
		if seen[tpl.ID] {
			t.Fatalf("duplicate %s", tpl.ID)
		}
		seen[tpl.ID] = true
	}
	// The client must use the documented maximum page size.
	for _, r := range f.Requests() {
		if !strings.Contains(r.Query, "pageSize=100") {
			t.Errorf("request %q did not ask for pageSize=100", r.Query)
		}
	}
}

func TestPaginateGeneric(t *testing.T) {
	pages := []int{}
	got, err := hevy.Paginate(context.Background(), func(_ context.Context, page int) ([]int, int, error) {
		pages = append(pages, page)
		return []int{page * 10, page*10 + 1}, 4, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8 || len(pages) != 4 {
		t.Fatalf("got=%v pages=%v", got, pages)
	}
	// Zero pages (empty list) must stop after the first fetch.
	n := 0
	got, err = hevy.Paginate(context.Background(), func(context.Context, int) ([]int, int, error) { n++; return nil, 0, nil })
	if err != nil || len(got) != 0 || n != 1 {
		t.Fatalf("empty: %v %v %d", got, err, n)
	}
	// Errors propagate.
	boom := errors.New("boom")
	_, err = hevy.Paginate(context.Background(), func(context.Context, int) ([]int, int, error) { return nil, 0, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestPaginateStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := hevy.Paginate(ctx, func(context.Context, int) ([]int, int, error) {
		calls++
		cancel()
		return []int{1}, 100, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestRetryOn5xxWithExponentialBackoff(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 503, 3, "")
	rec := &recorder{}
	c := newClient(t, f.URL, rec)
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatalf("expected success after 3 retries: %v", err)
	}
	if n := f.Count("GET", "/v1/user/info"); n != 4 {
		t.Errorf("attempts = %d, want 4", n)
	}
	// Jitter is pinned to 0, so each wait is half the capped exponential
	// step: 1s/2, 2s/2, 4s/2.
	want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second}
	if len(rec.sleeps) != len(want) {
		t.Fatalf("sleeps = %v", rec.sleeps)
	}
	for i := range want {
		if rec.sleeps[i] != want[i] {
			t.Errorf("sleep[%d] = %v, want %v", i, rec.sleeps[i], want[i])
		}
	}
}

func TestBackoffIsCappedAndJittered(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 500, 3, "")
	rec := &recorder{}
	c, _ := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: fakehevy.TestAPIKey, Retry: hevy.RetryPolicy{
		MaxRetries: 3, BaseDelay: 4 * time.Second, MaxDelay: 5 * time.Second,
		Sleep: rec.sleep, Jitter: func() float64 { return 0.999999 }, // upper bound
	}})
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, d := range rec.sleeps {
		if d > 5*time.Second || d < 2500*time.Millisecond {
			t.Errorf("sleep[%d] = %v outside [2.5s, 5s]", i, d)
		}
	}
	if rec.sleeps[1] < 4900*time.Millisecond {
		t.Errorf("second step should be at the 5s cap, got %v", rec.sleeps[1])
	}
}

func TestRetryAfterSecondsIsHonoured(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 429, 2, "7")
	rec := &recorder{}
	c := newClient(t, f.URL, rec)
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.sleeps) != 2 || rec.sleeps[0] != 7*time.Second || rec.sleeps[1] != 7*time.Second {
		t.Fatalf("sleeps = %v, want [7s 7s]", rec.sleeps)
	}
}

func TestRetryAfterHTTPDateIsHonoured(t *testing.T) {
	f := fakehevy.New(t)
	when := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	f.Fail("GET", "/v1/user/info", 429, 1, when)
	rec := &recorder{}
	c := newClient(t, f.URL, rec)
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.sleeps) != 1 || rec.sleeps[0] < 80*time.Second || rec.sleeps[0] > 91*time.Second {
		t.Fatalf("sleeps = %v, want about 90s", rec.sleeps)
	}
}

func TestRetryAfterIsBounded(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 429, 1, "86400")
	rec := &recorder{}
	c := newClient(t, f.URL, rec)
	if _, err := c.UserInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.sleeps[0] != 5*time.Minute {
		t.Fatalf("sleep = %v, want the 5m ceiling", rec.sleeps[0])
	}
}

func TestRetriesGiveUpAndSurfaceTheError(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 429, 100, "")
	c := newClient(t, f.URL, &recorder{})
	_, err := c.UserInfo(context.Background())
	var ae *hevy.APIError
	if !errors.As(err, &ae) || ae.StatusCode != 429 {
		t.Fatalf("want 429 APIError, got %v", err)
	}
	if n := f.Count("GET", "/v1/user/info"); n != 4 {
		t.Errorf("attempts = %d, want 1 + 3 retries", n)
	}
}

func TestNoRetryOnClientErrors(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 400, 5, "")
	rec := &recorder{}
	c := newClient(t, f.URL, rec)
	if _, err := c.UserInfo(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if n := f.Count("GET", "/v1/user/info"); n != 1 || len(rec.sleeps) != 0 {
		t.Errorf("attempts=%d sleeps=%v; 4xx other than 429 must not retry", n, rec.sleeps)
	}
}

func TestRetriesCanBeDisabled(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 500, 5, "")
	c, _ := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: fakehevy.TestAPIKey, Retry: hevy.RetryPolicy{MaxRetries: -1}})
	_, _ = c.UserInfo(context.Background())
	if n := f.Count("GET", "/v1/user/info"); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestRetrySleepHonoursContextCancellation(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 429, 100, "60")
	c, _ := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: fakehevy.TestAPIKey})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.UserInfo(ctx)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v after %v; should abort promptly on ctx expiry", err, time.Since(start))
	}
}

func TestRequestBodyIsReplayedOnRetry(t *testing.T) {
	var bodies []string
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if n.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"id":1}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, &recorder{})
	resp, err := c.API().PostV1ExerciseTemplatesWithBodyWithResponse(context.Background(), "application/json", strings.NewReader(`{"exercise":{"title":"x"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != 200 {
		t.Fatalf("status %d", resp.StatusCode())
	}
	if len(bodies) != 3 {
		t.Fatalf("bodies = %q", bodies)
	}
	for i, b := range bodies {
		if b != `{"exercise":{"title":"x"}}` {
			t.Errorf("attempt %d body = %q", i, b)
		}
	}
}

func TestGetExerciseTemplateNotFound(t *testing.T) {
	f := fakehevy.New(t)
	c := newClient(t, f.URL, &recorder{})
	got, err := c.GetExerciseTemplate(context.Background(), "TEST0001")
	if err != nil || got.Title != "Bench Press (Barbell)" || got.Equipment != "barbell" || len(got.SecondaryMuscleGroups) != 2 {
		t.Fatalf("got %+v err %v", got, err)
	}
	_, err = c.GetExerciseTemplate(context.Background(), "NOPE")
	if !errors.Is(err, hevy.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestTemplateCacheLoadsOnceAndIndexes(t *testing.T) {
	f := fakehevy.New(t)
	c := newClient(t, f.URL, &recorder{})

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Templates(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := f.Count("GET", "/v1/exercise_templates"); n != 1 {
		t.Fatalf("list requests = %d, want exactly 1 (cache must be shared)", n)
	}

	tpls, _ := c.Templates(context.Background())
	if got, ok := tpls.ByID("TEST0005"); !ok || got.Title != "Pull Up" {
		t.Errorf("ByID = %+v %v", got, ok)
	}
	if _, ok := tpls.ByID("test0005"); ok {
		t.Error("ids are case-sensitive")
	}
	got := tpls.ByTitle("  bEnCh PrEsS (barbell) ")
	if len(got) != 1 || got[0].ID != "TEST0001" {
		t.Errorf("ByTitle = %+v", got)
	}
	if len(tpls.ByTitle("nothing like this")) != 0 {
		t.Error("expected no match")
	}
	if len(tpls.All()) != len(fakehevy.DefaultTemplates()) {
		t.Errorf("All = %d", len(tpls.All()))
	}
	if n := f.Count("GET", "/v1/exercise_templates"); n != 1 {
		t.Errorf("lookups must not hit the API; list requests = %d", n)
	}
}

func TestTemplateCacheDuplicateTitles(t *testing.T) {
	tpls := fakehevy.DefaultTemplates()
	dup := tpls[0]
	dup.ID, dup.IsCustom = "TESTDUP1", true
	f := fakehevy.New(t, fakehevy.WithTemplates(append(tpls, dup)))
	c := newClient(t, f.URL, &recorder{})
	cache, err := c.Templates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.ByTitle("bench press (barbell)"); len(got) != 2 {
		t.Fatalf("want both matches, got %+v", got)
	}
}

func TestTemplateCacheDoesNotCacheFailures(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/exercise_templates", 400, 1, "")
	c := newClient(t, f.URL, &recorder{})
	if _, err := c.Templates(context.Background()); err == nil {
		t.Fatal("expected first load to fail")
	}
	if _, err := c.Templates(context.Background()); err != nil {
		t.Fatalf("second load should retry and succeed: %v", err)
	}
}
