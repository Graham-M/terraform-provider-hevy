package fakehevy_test

import (
	"encoding/json"
	"net/http"
	"strings"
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

func send(t *testing.T, f *fakehevy.Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, f.URL+path, strings.NewReader(body))
	req.Header.Set("api-key", fakehevy.TestAPIKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestRoutineEndpoints(t *testing.T) {
	f := fakehevy.New(t)
	f.AddFolder("F")
	const body = `{"routine":{"title":"A","folder_id":1,"notes":"n","exercises":[{"exercise_template_id":"TEST0001","pinned_notes":[{"content":"p"}],
	  "sets":[{"type":"normal","weight_kg":62.5,"reps":5,"rep_range":{"start":3,"end":5}}]}]}}`
	code, out := send(t, f, "POST", "/v1/routines", body)
	rt, _ := out["routine"].(map[string]any)
	if code != 201 || rt == nil || rt["id"] == nil || rt["title"] != "A" || rt["folder_id"].(float64) != 1 {
		t.Fatalf("POST: %d %v", code, out)
	}
	if _, has := rt["notes"]; has {
		t.Error("the documented Routine response has no routine notes")
	}
	ex := rt["exercises"].([]any)[0].(map[string]any)
	if ex["title"] != "Bench Press (Barbell)" || ex["notes"] != "p" || len(ex["pinned_notes"].([]any)) != 1 {
		t.Errorf("exercise shape: %v", ex)
	}
	set := ex["sets"].([]any)[0].(map[string]any)
	if set["weight_kg"].(float64) != 62.5 || set["distance_meters"] != nil || set["rep_range"].(map[string]any)["end"].(float64) != 5 {
		t.Errorf("set shape: %v", set)
	}
	id := rt["id"].(string)

	if code, out = send(t, f, "GET", "/v1/routines/"+id, ""); code != 200 || out["routine"] == nil {
		t.Errorf("GET: %d %v", code, out)
	}
	// PUT replaces the whole routine, and may move it back to the default folder.
	code, out = send(t, f, "PUT", "/v1/routines/"+id, `{"routine":{"title":"B","folder_id":null,"exercises":[{"exercise_template_id":"TEST0002","sets":[{"type":"warmup","reps":3}]}]}}`)
	rt, _ = out["routine"].(map[string]any)
	if code != 200 || rt["title"] != "B" || rt["folder_id"] != nil || len(rt["exercises"].([]any)) != 1 {
		t.Errorf("PUT: %d %v", code, out)
	}
	if got := f.Routines(); len(got) != 1 || got[0].Exercises[0].ExerciseTemplateID != "TEST0002" {
		t.Errorf("stored: %+v", got)
	}
	// No DELETE route, exactly like the real API.
	if code, _ = send(t, f, "DELETE", "/v1/routines/"+id, ""); code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: %d, want 405", code)
	}
	if code, _ = send(t, f, "GET", "/v1/routines/nope", ""); code != 404 {
		t.Errorf("GET missing: %d", code)
	}
	if code, _ = send(t, f, "PUT", "/v1/routines/nope", `{"routine":{"title":"x","exercises":[]}}`); code != 404 {
		t.Errorf("PUT missing: %d", code)
	}
}

func TestRoutineBadRequests(t *testing.T) {
	f := fakehevy.New(t)
	for name, body := range map[string]string{
		"not json":         `{`,
		"no title":         `{"routine":{"exercises":[]}}`,
		"no exercises":     `{"routine":{"title":"x"}}`,
		"unknown template": `{"routine":{"title":"x","exercises":[{"exercise_template_id":"NOPE","sets":[]}]}}`,
		"unknown folder":   `{"routine":{"title":"x","folder_id":99,"exercises":[]}}`,
		"bad set type":     `{"routine":{"title":"x","exercises":[{"exercise_template_id":"TEST0001","sets":[{"type":"heavy"}]}]}}`,
		"fractional reps":  `{"routine":{"title":"x","exercises":[{"exercise_template_id":"TEST0001","sets":[{"type":"normal","reps":1.5}]}]}}`,
		"empty note":       `{"routine":{"title":"x","exercises":[{"exercise_template_id":"TEST0001","pinned_notes":[{"content":""}],"sets":[]}]}}`,
	} {
		if code, _ := send(t, f, "POST", "/v1/routines", body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if n := len(f.Routines()); n != 0 {
		t.Errorf("%d routines stored from bad requests", n)
	}
}

func TestRoutineListPagination(t *testing.T) {
	f := fakehevy.New(t)
	for i := 0; i < 23; i++ {
		send(t, f, "POST", "/v1/routines", `{"routine":{"title":"R","exercises":[]}}`)
	}
	_, out := send(t, f, "GET", "/v1/routines?page=3&pageSize=10", "")
	if out["page_count"].(float64) != 3 || len(out["routines"].([]any)) != 3 {
		t.Errorf("page 3: %v", out)
	}
	if code, _ := send(t, f, "GET", "/v1/routines?pageSize=11", ""); code != 400 {
		t.Errorf("pageSize 11: %d, want 400 (max 10)", code)
	}
}

func status(t *testing.T, f *fakehevy.Server, method, path, body string) int {
	t.Helper()
	c, _ := send(t, f, method, path, body)
	return c
}

func TestBodyMeasurementSemantics(t *testing.T) {
	f := fakehevy.New(t)
	if c := status(t, f, "POST", "/v1/body_measurements", `{"date":"2024-01-02","weight_kg":80}`); c != 201 {
		t.Fatalf("create: %d", c)
	}
	if c := status(t, f, "POST", "/v1/body_measurements", `{"date":"2024-01-02"}`); c != 409 {
		t.Errorf("duplicate date: %d, want 409", c)
	}
	for _, body := range []string{`{}`, `{"date":"yesterday"}`, `{"date":"2024-01-03","weight_kg":"heavy"}`, `nope`} {
		if c := status(t, f, "POST", "/v1/body_measurements", body); c != 400 {
			t.Errorf("%s: %d, want 400", body, c)
		}
	}
	if c := status(t, f, "DELETE", "/v1/body_measurements/2024-01-02", ""); c != 405 {
		t.Errorf("DELETE: %d, want 405 (the API has none)", c)
	}
	if c := status(t, f, "PUT", "/v1/body_measurements/2030-01-01", `{}`); c != 404 {
		t.Errorf("PUT missing: %d", c)
	}
	if status(t, f, "PUT", "/v1/body_measurements/2024-01-02", `{"waist":70}`) != 200 {
		t.Fatal("put")
	}
	if m := f.BodyMeasurements(); len(m) != 1 || m[0].WeightKg != nil || *m[0].Waist != 70 {
		t.Errorf("PUT should overwrite all fields: %+v", m)
	}
}

func TestCustomTemplateValidation(t *testing.T) {
	f := fakehevy.New(t)
	ok := `{"exercise":{"title":"A","exercise_type":"duration","equipment_category":"none","muscle_group":"other","other_muscles":["chest"]}}`
	if c := status(t, f, "POST", "/v1/exercise_templates", ok); c != 200 {
		t.Fatalf("valid: %d", c)
	}
	for _, bad := range []string{`{}`, `{"exercise":{"title":""}}`, strings.Replace(ok, `"duration"`, `"cardio"`, 1), strings.Replace(ok, `"chest"`, `"toes"`, 1)} {
		if c := status(t, f, "POST", "/v1/exercise_templates", bad); c != 400 {
			t.Errorf("%s: %d, want 400", bad, c)
		}
	}
	if c := status(t, f, "DELETE", "/v1/exercise_templates/9001", ""); c != 405 {
		t.Errorf("DELETE: %d, want 405", c)
	}
}
