package fakehevy_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func get(t *testing.T, f *fakehevy.Server, path, key string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("GET", f.URL+path, nil)
	if key != "" {
		req.Header.Set("api-key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func TestAPIKeyIsChecked(t *testing.T) {
	f := fakehevy.New(t)
	for _, key := range []string{"", "wrong"} {
		if code, _ := get(t, f, "/v1/user/info", key); code != http.StatusUnauthorized {
			t.Errorf("key %q: status %d, want 401", key, code)
		}
	}
	if code, body := get(t, f, "/v1/user/info", fakehevy.TestAPIKey); code != 200 || body["data"] == nil {
		t.Errorf("good key: %d %v", code, body)
	}
}

func TestTemplatePagination(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithTemplates(fakehevy.ManyTemplates(25)))
	code, body := get(t, f, "/v1/exercise_templates?page=3&pageSize=10", fakehevy.TestAPIKey)
	if code != 200 {
		t.Fatal(code)
	}
	if body["page"].(float64) != 3 || body["page_count"].(float64) != 3 || len(body["exercise_templates"].([]any)) != 5 {
		t.Errorf("unexpected page: %v", body)
	}
	// Past the end: empty page, not an error.
	_, body = get(t, f, "/v1/exercise_templates?page=9&pageSize=10", fakehevy.TestAPIKey)
	if n := len(body["exercise_templates"].([]any)); n != 0 {
		t.Errorf("page past the end has %d items", n)
	}
}

func TestPageBoundsMatchTheRealAPI(t *testing.T) {
	f := fakehevy.New(t)
	for _, q := range []string{"pageSize=101", "pageSize=0", "page=0", "page=x"} {
		if code, _ := get(t, f, "/v1/exercise_templates?"+q, fakehevy.TestAPIKey); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", q, code)
		}
	}
}

func TestTemplateByIDAndNotFound(t *testing.T) {
	f := fakehevy.New(t)
	if code, body := get(t, f, "/v1/exercise_templates/TEST0001", fakehevy.TestAPIKey); code != 200 || body["title"] != "Bench Press (Barbell)" {
		t.Errorf("%d %v", code, body)
	}
	if code, _ := get(t, f, "/v1/exercise_templates/NOPE", fakehevy.TestAPIKey); code != http.StatusNotFound {
		t.Errorf("status %d, want 404", code)
	}
}

func TestNoDeleteRoutesExist(t *testing.T) {
	f := fakehevy.New(t)
	req, _ := http.NewRequest("DELETE", f.URL+"/v1/exercise_templates/TEST0001", nil)
	req.Header.Set("api-key", fakehevy.TestAPIKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE status %d, want 405 (the real API has no DELETE for templates)", resp.StatusCode)
	}
}
