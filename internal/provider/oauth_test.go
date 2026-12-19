package provider

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// oauthFixture is a fake API plus fake auth worker plus a token file that
// expires in expiresIn. All token values are fake.
func oauthFixture(t *testing.T, path string, expiresIn time.Duration) (*fakehevy.Server, *fakehevy.AuthWorker) {
	t.Helper()
	w := fakehevy.NewAuthWorker(t, 0)
	f := fakehevy.New(t, fakehevy.WithBearer(w.ValidAccess))
	w.Seed("fake-access-seed", "fake-refresh-seed")
	err := hevy.WriteTokenFile(path, hevy.TokenFile{
		AccessToken: "fake-access-seed", RefreshToken: "fake-refresh-seed",
		ExpiresAt: time.Now().Add(expiresIn), UserID: "fake-id", Username: "fake_user",
	})
	if err != nil {
		t.Fatal(err)
	}
	return f, w
}

func readUserStep(config string) resource.TestStep {
	return resource.TestStep{
		Config: config + readUser,
		Check:  resource.TestCheckResourceAttr("data.hevy_user.me", "username", "tf-test"),
	}
}

func TestProviderOAuthRefreshesExpiredToken(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token.json")
	f, w := oauthFixture(t, p, -time.Minute)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{readUserStep(`provider "hevy" {
  token_file = "` + p + `"
  auth_url   = "` + w.URL + `"
  base_url   = "` + f.URL + `"
}`)},
	})
	if w.Refreshes() == 0 {
		t.Fatal("expired token was not refreshed")
	}
	for _, r := range f.Requests() {
		if r.APIKey != "" {
			t.Fatalf("OAuth mode sent an api-key header: %+v", r)
		}
	}
}

func TestProviderOAuthFromEnvAndFreshToken(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token.json")
	f, w := oauthFixture(t, p, 30*time.Minute)
	t.Setenv(EnvTokenFile, p)
	t.Setenv(EnvAuthURL, w.URL)
	t.Setenv(EnvBaseURL, f.URL)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []resource.TestStep{readUserStep(`provider "hevy" {}`)},
	})
	if w.Refreshes() != 0 {
		t.Fatal("a fresh token was refreshed")
	}
}

func TestProviderOAuthDefaultTokenPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	f, w := oauthFixture(t, filepath.Join(home, ".config", "hevy", "token.json"), 30*time.Minute)
	t.Setenv(EnvAuthURL, w.URL)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []resource.TestStep{readUserStep(`provider "hevy" { base_url = "` + f.URL + `" }`)},
	})
}

// The default token file must not turn an explicit api_key into a conflict.
func TestProviderAPIKeyBeatsDefaultTokenFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, _ = oauthFixture(t, filepath.Join(home, ".config", "hevy", "token.json"), 30*time.Minute)
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []resource.TestStep{readUserStep(providerConfig(f))},
	})
	if reqs := f.Requests(); len(reqs) == 0 || reqs[0].APIKey != fakehevy.TestAPIKey {
		t.Fatalf("api key not used: %+v", reqs)
	}
}

func TestProviderOAuthWithoutAuthURLFailsOnlyWhenRefreshNeeded(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token.json")
	f, _ := oauthFixture(t, p, -time.Minute)
	configCase(t, `provider "hevy" {
  token_file = "`+p+`"
  base_url   = "`+f.URL+`"
}`, `auth_url`)
}

func TestProviderOAuthExpandsTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	f, w := oauthFixture(t, filepath.Join(home, "tok.json"), 30*time.Minute)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{readUserStep(`provider "hevy" {
  token_file = "~/tok.json"
  auth_url   = "` + w.URL + `"
  base_url   = "` + f.URL + `"
}`)},
	})
}
