package provider

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// TestMain scrubs the environment so a developer's real Hevy credentials can
// never leak into a test run.
func TestMain(m *testing.M) {
	for _, k := range []string{EnvAPIKey, EnvTokenFile, EnvAuthURL, EnvBaseURL} {
		_ = os.Unsetenv(k)
	}
	// An empty HOME so the default token file (~/.config/hevy/token.json)
	// can never be a developer's real one.
	home, err := os.MkdirTemp("", "hevy-provider-test-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// loopbackOnly refuses to dial anything that is not 127.0.0.0/8 or ::1, so
// that no test can reach api.hevyapp.com (or anything else) by mistake.
type loopbackOnly struct{ attempted chan string }

func (l loopbackOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	host, _, err := net.SplitHostPort(req.URL.Host)
	if err != nil {
		host = req.URL.Hostname()
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		select {
		case l.attempted <- req.URL.Host:
		default:
		}
		return nil, fmt.Errorf("test guard: refusing request to non-loopback host %q", req.URL.Host)
	}
	return http.DefaultTransport.RoundTrip(req)
}

// testProviders builds the provider with the loopback-only transport and
// instant retries.
func testProviders() map[string]func() (tfprotov6.ProviderServer, error) {
	p := &hevyProvider{
		version:    "test",
		httpClient: &http.Client{Transport: loopbackOnly{attempted: make(chan string, 1)}, Timeout: 30 * time.Second},
		retry: hevy.RetryPolicy{
			MaxRetries: 3,
			Sleep:      func(context.Context, time.Duration) error { return nil },
		},
	}
	return map[string]func() (tfprotov6.ProviderServer, error){
		"hevy": providerserver.NewProtocol6WithError(p),
	}
}

func providerConfig(f *fakehevy.Server) string {
	return fmt.Sprintf(`
provider "hevy" {
  api_key  = %q
  base_url = %q
}
`, fakehevy.TestAPIKey, f.URL)
}

func TestLoopbackGuardRefusesRealAPI(t *testing.T) {
	g := &http.Client{Transport: loopbackOnly{attempted: make(chan string, 1)}}
	for _, u := range []string{"https://api.hevyapp.com/v1/user/info", "https://hevy.com/", "http://192.168.1.1/"} {
		resp, err := g.Get(u)
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("guard let %s through", u)
		}
	}
}
