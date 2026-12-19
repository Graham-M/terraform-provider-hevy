package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

// A trivial data source read forces provider configuration.
const readUser = "\n" + `data "hevy_user" "me" {}`

func configCase(t *testing.T, config string, expect string) {
	t.Helper()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config:      config + readUser,
			ExpectError: regexp.MustCompile(expect),
		}},
	})
}

func TestProviderMissingCredentials(t *testing.T) {
	f := fakehevy.New(t)
	configCase(t, `provider "hevy" { base_url = "`+f.URL+`" }`, `Missing\s+Hevy\s+credentials`)
}

func TestProviderBothCredentials(t *testing.T) {
	f := fakehevy.New(t)
	configCase(t, `provider "hevy" {
  api_key    = "test-key"
  token_file = "/nonexistent/token.json"
  base_url   = "`+f.URL+`"
}`, `Conflicting\s+Hevy\s+credentials`)
}

func TestProviderEnvAPIKeyAndTokenFileConflict(t *testing.T) {
	f := fakehevy.New(t)
	t.Setenv(EnvAPIKey, "test-key")
	t.Setenv(EnvTokenFile, "/nonexistent/token.json")
	configCase(t, `provider "hevy" { base_url = "`+f.URL+`" }`, `Conflicting\s+Hevy\s+credentials`)
}

func TestProviderTokenFileNotImplementedYet(t *testing.T) {
	f := fakehevy.New(t)
	configCase(t, `provider "hevy" {
  token_file = "/nonexistent/token.json"
  base_url   = "`+f.URL+`"
}`, `OAuth\s+is\s+not\s+implemented\s+yet`)
}

func TestProviderInvalidDestroyMode(t *testing.T) {
	f := fakehevy.New(t)
	configCase(t, `provider "hevy" {
  api_key      = "test-key"
  base_url     = "`+f.URL+`"
  destroy_mode = "yeet"
}`, `(?s)destroy_mode.*rename.*abandon`)
}

func TestProviderValidDestroyModes(t *testing.T) {
	f := fakehevy.New(t)
	for _, mode := range []string{"rename", "abandon"} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps: []resource.TestStep{{
				Config: `provider "hevy" {
  api_key      = "test-key"
  base_url     = "` + f.URL + `"
  destroy_mode = "` + mode + `"
}` + readUser,
				Check: resource.TestCheckResourceAttr("data.hevy_user.me", "username", "tf-test"),
			}},
		})
	}
}

func TestProviderInvalidBaseURL(t *testing.T) {
	configCase(t, `provider "hevy" {
  api_key  = "test-key"
  base_url = "ftp://example.invalid"
}`, `Invalid\s+base_url`)
}

func TestProviderEnvVars(t *testing.T) {
	f := fakehevy.New(t)
	t.Setenv(EnvAPIKey, fakehevy.TestAPIKey)
	t.Setenv(EnvBaseURL, f.URL)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: `provider "hevy" {}` + readUser,
			Check:  resource.TestCheckResourceAttr("data.hevy_user.me", "username", "tf-test"),
		}},
	})
	if got := f.Requests(); len(got) == 0 || got[0].APIKey != fakehevy.TestAPIKey {
		t.Fatalf("api key from %s was not sent: %+v", EnvAPIKey, got)
	}
}

func TestProviderAttributeBeatsEnv(t *testing.T) {
	f := fakehevy.New(t)
	t.Setenv(EnvAPIKey, "env-key-should-lose")
	t.Setenv(EnvBaseURL, "http://127.0.0.1:1") // would fail if used
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: providerConfig(f) + readUser,
			Check:  resource.TestCheckResourceAttr("data.hevy_user.me", "username", "tf-test"),
		}},
	})
}

func TestProviderWrongKeyShowsAPIError(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithAPIKey("some-other-key"))
	configCase(t, providerConfig(f), `HTTP\s+401`)
}

func TestProviderSendsUserAgentAndKey(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []resource.TestStep{{Config: providerConfig(f) + readUser}},
	})
	reqs := f.Requests()
	if len(reqs) == 0 {
		t.Fatal("no requests reached the fake")
	}
	for _, r := range reqs {
		if r.UserAgent != "terraform-provider-hevy/test" || r.APIKey != fakehevy.TestAPIKey {
			t.Errorf("request %+v has wrong user agent or key", r)
		}
	}
}

func TestProviderRetriesTransientErrors(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("GET", "/v1/user/info", 429, 2, "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: providerConfig(f) + readUser,
			Check:  resource.TestCheckResourceAttr("data.hevy_user.me", "username", "tf-test"),
		}},
	})
}
