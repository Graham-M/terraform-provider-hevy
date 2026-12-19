package hevy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func routineClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Options{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reply(body string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestParseRoutineLooseEncodings(t *testing.T) {
	// Whole numbers written as 60.0, numbers as strings, empty strings, null,
	// a 0-0 rep_range, a folder id above 2^24, an exact 62.3.
	body := `{"routine": {
	  "id": "r-1", "title": "T", "folder_id": 16777217,
	  "exercises": [
	    {"index": 1, "exercise_template_id": "B", "rest_seconds": "", "notes": null, "superset_id": 0,
	     "sets": [{"index": 0, "type": "normal", "weight_kg": 60.0, "reps": 10.0}]},
	    {"index": 0, "exercise_template_id": "A", "rest_seconds": 90.0, "notes": "x", "pinned_notes": [{"content": "p1"}, {"content": "p2"}],
	     "sets": [
	       {"index": 1, "type": "dropset", "weight_kg": 62.3, "reps": null, "rep_range": {"start": 0, "end": 0}, "distance_meters": "", "duration_seconds": null, "custom_metric": 0},
	       {"index": 0, "type": "warmup", "weight_kg": "102.5", "reps": 5, "rep_range": {"start": 8, "end": 12}}
	     ]}
	  ]}}`
	r, err := parseRoutine([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if r.FolderID == nil || *r.FolderID != 16777217 {
		t.Errorf("folder id lost precision: %v", r.FolderID)
	}
	if r.Exercises[0].TemplateID != "A" || r.Exercises[1].TemplateID != "B" {
		t.Fatalf("exercises not ordered by index: %+v", r.Exercises)
	}
	a, b := r.Exercises[0], r.Exercises[1]
	if a.Sets[0].Type != "warmup" || *a.Sets[0].WeightKg != 102.5 || a.Sets[1].Type != "dropset" {
		t.Errorf("sets not ordered by index: %+v", a.Sets)
	}
	if *a.Sets[1].WeightKg != 62.3 {
		t.Errorf("62.3 became %v", *a.Sets[1].WeightKg)
	}
	if a.Sets[1].Reps != nil || a.Sets[1].DistanceMeters != nil || a.Sets[1].DurationSeconds != nil {
		t.Errorf("null / empty string should be nil: %+v", a.Sets[1])
	}
	if *a.Sets[1].CustomMetric != 0 || *a.Sets[1].RepRange.Start != 0 {
		t.Errorf("zero should stay zero here (normalising is the provider's job): %+v", a.Sets[1])
	}
	if *a.Sets[0].RepRange.Start != 8 || *a.Sets[0].RepRange.End != 12 {
		t.Errorf("rep_range: %+v", a.Sets[0].RepRange)
	}
	if *a.RestSeconds != 90 || a.Notes != "p1\np2" {
		t.Errorf("exercise a: %+v", a)
	}
	if b.RestSeconds != nil || b.Notes != "" || *b.SupersetID != 0 || *b.Sets[0].WeightKg != 60 || *b.Sets[0].Reps != 10 {
		t.Errorf("exercise b: %+v", b)
	}
	if r.Notes != nil {
		t.Errorf("a response without notes must leave Notes nil, got %q", *r.Notes)
	}
}

func TestParseRoutineShapes(t *testing.T) {
	r, err := parseRoutine([]byte(`{"routine": [{"id": "r-2", "title": "In array", "folder_id": null, "notes": null, "exercises": []}]}`))
	if err != nil || r.ID != "r-2" || r.FolderID != nil || r.Notes == nil || *r.Notes != "" {
		t.Errorf("array-wrapped routine: %+v %v", r, err)
	}
	for _, bad := range []string{`{}`, `{"routine": null}`, `{"routine": []}`, `{"routine": {"title": "no id"}}`, `not json`,
		`{"routine": {"id": "x", "exercises": [{"sets": [{"reps": 1.5}]}]}}`,
		`{"routine": {"id": "x", "exercises": [{"sets": [{"weight_kg": "heavy"}]}]}}`} {
		if _, err := parseRoutine([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRoutineRequestBodies(t *testing.T) {
	var bodies []map[string]any
	var methods []string
	c := routineClient(t, func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		bodies = append(bodies, m)
		methods = append(methods, r.Method+" "+r.URL.Path)
		reply(`{"routine": {"id": "r-1", "title": "T", "exercises": []}}`, map[string]int{"POST": 201, "PUT": 200}[r.Method])(w, r)
	})
	w1, w2, reps, one := 62.5, 102.5, int64(8), int64(1)
	in := Routine{Title: "T", Exercises: []RoutineExercise{
		{TemplateID: "A", Notes: "note", Sets: []RoutineSet{
			{Type: "normal", WeightKg: &w1, Reps: &reps},
			{Type: "warmup", WeightKg: &w2, RepRange: &RepRange{Start: &one, End: &reps}},
		}},
		{TemplateID: "B", Sets: []RoutineSet{{Type: "normal"}}},
	}}
	if _, err := c.CreateRoutine(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	folder := int64(9007199254740993 >> 1)
	in.FolderID = &folder
	if _, err := c.UpdateRoutine(context.Background(), "r-1", in); err != nil {
		t.Fatal(err)
	}
	if methods[0] != "POST /v1/routines" || methods[1] != "PUT /v1/routines/r-1" {
		t.Fatalf("calls: %v", methods)
	}
	post := bodies[0]["routine"].(map[string]any)
	put := bodies[1]["routine"].(map[string]any)
	if _, has := post["notes"]; has {
		t.Error("POST must omit an empty routine note")
	}
	if n, has := put["notes"]; !has || n != nil {
		t.Errorf("PUT must send notes: null, got %v (present %v)", n, has)
	}
	if f, has := post["folder_id"]; !has || f != nil {
		t.Errorf("POST folder_id should be explicit null: %v", f)
	}
	if put["folder_id"].(float64) != float64(folder) {
		t.Errorf("PUT folder_id %v", put["folder_id"])
	}
	ex := post["exercises"].([]any)
	e0, e1 := ex[0].(map[string]any), ex[1].(map[string]any)
	if pn := e0["pinned_notes"].([]any); len(pn) != 1 || pn[0].(map[string]any)["content"] != "note" {
		t.Errorf("pinned_notes: %v", e0["pinned_notes"])
	}
	if pn, ok := e1["pinned_notes"].([]any); !ok || len(pn) != 0 {
		t.Errorf("no notes must be [] (it clears them), got %v", e1["pinned_notes"])
	}
	if _, has := e0["notes"]; has {
		t.Error("deprecated notes field must not be sent")
	}
	s0, s1 := e0["sets"].([]any)[0].(map[string]any), e0["sets"].([]any)[1].(map[string]any)
	if s0["weight_kg"].(float64) != 62.5 || s1["weight_kg"].(float64) != 102.5 {
		t.Errorf("weights: %v %v", s0["weight_kg"], s1["weight_kg"])
	}
	if v, has := s0["duration_seconds"]; !has || v != nil {
		t.Errorf("unset set fields must be explicit null: %v", s0)
	}
	if rr := s1["rep_range"].(map[string]any); rr["start"].(float64) != 1 || rr["end"].(float64) != 8 {
		t.Errorf("rep_range: %v", rr)
	}
	// The live PUT rejects "rep_range": null, so an unset range is omitted.
	if v, has := s0["rep_range"]; has {
		t.Errorf("unset rep_range must be omitted, got %v", v)
	}
}

func TestRoutineCallErrors(t *testing.T) {
	c := routineClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST":
			reply(`{"error":"routine-limit-exceeded","message":"Free accounts are limited to 4 routines."}`, 403)(w, r)
		default:
			reply(`{"error":"Routine doesn't exist"}`, 404)(w, r)
		}
	})
	ctx := context.Background()
	if _, err := c.CreateRoutine(ctx, Routine{Title: "x"}); err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "limited to 4") {
		t.Errorf("create: %v", err)
	}
	if _, err := c.GetRoutine(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := c.UpdateRoutine(ctx, "nope", Routine{Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update: %v", err)
	}
}
