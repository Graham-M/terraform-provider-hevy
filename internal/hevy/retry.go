package hevy

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// RetryPolicy controls retries of 429 and 5xx responses.
//
// Hevy's published limits (https://developers.hevy.com/rate-limits) are fixed
// windows: 1,000 requests per 5 minutes per IP address, plus per-account
// limits on creating and updating routines (40 and 20 per 5 minutes), folders
// (20 per 5 minutes) and pinned notes (100 per 5 minutes). Over-limit
// requests get a 429 with an empty body and NO Retry-After header, so the
// backoff here is the only pacing; Retry-After is honoured if it ever appears.
// Every field is configurable; zero values select the defaults.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the first attempt.
	// Default 5. Use a negative value to disable retries.
	MaxRetries int
	// BaseDelay is the first backoff step. Default 1s.
	BaseDelay time.Duration
	// MaxDelay caps a single computed backoff step. Default 30s.
	MaxDelay time.Duration

	// Sleep and Jitter exist for tests. Sleep waits d or until ctx is done.
	// Jitter returns a value in [0,1).
	Sleep  func(ctx context.Context, d time.Duration) error
	Jitter func() float64
}

// maxRetryAfter bounds how long a server-supplied Retry-After is honoured.
const maxRetryAfter = 5 * time.Minute

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxRetries == 0 {
		p.MaxRetries = 5
	}
	if p.MaxRetries < 0 {
		p.MaxRetries = 0
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = time.Second
	}
	if p.MaxDelay <= 0 {
		p.MaxDelay = 30 * time.Second
	}
	if p.Sleep == nil {
		p.Sleep = sleepCtx
	}
	if p.Jitter == nil {
		p.Jitter = rand.Float64
	}
	return p
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// backoff is "equal jitter" exponential backoff: half the capped exponential
// step plus a random share of the other half. attempt is 0 for the first retry.
func (p RetryPolicy) backoff(attempt int) time.Duration {
	d := p.BaseDelay
	for i := 0; i < attempt && d < p.MaxDelay; i++ {
		d *= 2
	}
	if d > p.MaxDelay {
		d = p.MaxDelay
	}
	half := d / 2
	return half + time.Duration(p.Jitter()*float64(d-half))
}

// retryAfter parses a Retry-After header (delta-seconds or HTTP date).
func retryAfter(h http.Header, now time.Time) (time.Duration, bool) {
	v := h.Get("Retry-After")
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return min(time.Duration(secs)*time.Second, maxRetryAfter), true
	}
	if t, err := http.ParseTime(v); err == nil {
		return min(max(t.Sub(now), 0), maxRetryAfter), true
	}
	return 0, false
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

type retryDoer struct {
	next   api.HttpRequestDoer
	policy RetryPolicy
	now    func() time.Time
}

func newRetryDoer(next api.HttpRequestDoer, p RetryPolicy) *retryDoer {
	return &retryDoer{next: next, policy: p.withDefaults(), now: time.Now}
}

// Do sends req, retrying 429 and 5xx responses. Requests with a body are
// replayed through req.GetBody (always set for the generated client's
// bytes.Reader bodies).
func (d *retryDoer) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	for attempt := 0; ; attempt++ {
		resp, err := d.next.Do(req)
		if err != nil || !retryable(resp.StatusCode) || attempt >= d.policy.MaxRetries {
			return resp, err
		}
		wait := d.policy.backoff(attempt)
		if ra, ok := retryAfter(resp.Header, d.now()); ok {
			wait = ra
		}
		// Drain and close so the connection is reused; the final response
		// (above) is returned unread.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err := d.policy.Sleep(ctx, wait); err != nil {
			return nil, err
		}
		if req.Body != nil && req.Body != http.NoBody {
			if req.GetBody == nil {
				// Cannot replay; give up on retrying and surface a clear error.
				return nil, &replayError{}
			}
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req = req.Clone(ctx)
			req.Body = body
		}
	}
}

type replayError struct{}

func (*replayError) Error() string { return "hevy: cannot retry request: body is not replayable" }
