package fakehevy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// RepRange is a set's rep target range.
type RepRange struct {
	Start *float64 `json:"start"`
	End   *float64 `json:"end"`
}

// RoutineSet is a stored set, in the shape of PutRoutinesRequestSet.
type RoutineSet struct {
	Type            string    `json:"type"`
	WeightKg        *float64  `json:"weight_kg"`
	Reps            *int      `json:"reps"`
	DistanceMeters  *int      `json:"distance_meters"`
	DurationSeconds *int      `json:"duration_seconds"`
	CustomMetric    *float64  `json:"custom_metric"`
	RepRange        *RepRange `json:"rep_range"`
}

type noteInput struct {
	Content string `json:"content"`
}

// RoutineExercise is a stored exercise. Notes holds the contents of its
// pinned notes in order.
type RoutineExercise struct {
	ExerciseTemplateID string       `json:"exercise_template_id"`
	SupersetID         *int         `json:"superset_id"`
	RestSeconds        *int         `json:"rest_seconds"`
	Notes              []string     `json:"-"`
	Sets               []RoutineSet `json:"sets"`
}

// Routine is a stored routine. Notes is stored but, like the documented
// Routine response schema, never returned.
type Routine struct {
	ID        string
	Title     string
	FolderID  *int
	Notes     *string
	Exercises []RoutineExercise
	CreatedAt string
	UpdatedAt string
}

// routineInput is the request body of POST and PUT /v1/routines.
type routineInput struct {
	Routine *struct {
		Title     *string `json:"title"`
		FolderID  *int    `json:"folder_id"`
		Notes     *string `json:"notes"`
		Exercises *[]struct {
			RoutineExercise
			PinnedNotes *[]noteInput `json:"pinned_notes"`
			LegacyNotes *string      `json:"notes"`
		} `json:"exercises"`
	} `json:"routine"`
}

var routineSetTypes = map[string]bool{"warmup": true, "normal": true, "failure": true, "dropset": true}

// WithRoutineQuirks makes routine responses use the loosest encodings the
// provider must tolerate: unset numbers as 0, unset rep_range as {0,0}, unset
// notes as "", whole numbers written as 60.0.
func WithRoutineQuirks() Option { return func(s *Server) { s.routineQuirks = true } }

// Routines returns a copy of every routine, oldest first.
func (s *Server) Routines() []Routine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Routine(nil), s.routines...)
}

// RemoveRoutine deletes a routine behind the provider's back (the real API
// cannot), to simulate removal in the Hevy app.
func (s *Server) RemoveRoutine(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.routines {
		if r.ID == id {
			s.routines = append(s.routines[:i], s.routines[i+1:]...)
			return true
		}
	}
	return false
}

// EditRoutine changes a stored routine behind the provider's back, to
// simulate drift. It reports whether the routine existed.
func (s *Server) EditRoutine(id string, edit func(*Routine)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.routines {
		if s.routines[i].ID == id {
			edit(&s.routines[i])
			return true
		}
	}
	return false
}

// validateRoutine converts and checks a request body the way the real API
// reports 400s. s.mu is held.
func (s *Server) validateRoutine(in routineInput) (Routine, string) {
	if in.Routine == nil || in.Routine.Title == nil || *in.Routine.Title == "" {
		return Routine{}, "Invalid request body: routine.title is required"
	}
	if in.Routine.Exercises == nil {
		return Routine{}, "Invalid request body: routine.exercises is required"
	}
	r := Routine{Title: *in.Routine.Title, FolderID: in.Routine.FolderID, Notes: in.Routine.Notes}
	if r.FolderID != nil {
		found := false
		for _, f := range s.folders {
			found = found || f.ID == *r.FolderID
		}
		if !found {
			return Routine{}, fmt.Sprintf("Routine folder %d not found", *r.FolderID)
		}
	}
	for i, e := range *in.Routine.Exercises {
		known := false
		for _, t := range s.templates {
			known = known || t.ID == e.ExerciseTemplateID
		}
		if !known {
			return Routine{}, fmt.Sprintf("Exercise template %q not found (exercise %d)", e.ExerciseTemplateID, i)
		}
		ex := e.RoutineExercise
		ex.Notes = nil
		switch {
		case e.PinnedNotes != nil:
			for _, n := range *e.PinnedNotes {
				if c := utf8.RuneCountInString(n.Content); c < 1 || c > maxNoteContent {
					return Routine{}, "Invalid request body: pinned note content must be 1-10000 characters"
				}
				ex.Notes = append(ex.Notes, n.Content)
			}
		case e.LegacyNotes != nil && *e.LegacyNotes != "":
			ex.Notes = []string{*e.LegacyNotes}
		}
		for j, st := range ex.Sets {
			if !routineSetTypes[st.Type] {
				return Routine{}, fmt.Sprintf("Invalid request body: exercise %d set %d has invalid type %q", i, j, st.Type)
			}
			if st.RepRange != nil && (st.RepRange.Start == nil || st.RepRange.End == nil) {
				return Routine{}, "Invalid request body: rep_range needs start and end"
			}
		}
		r.Exercises = append(r.Exercises, ex)
	}
	return r, ""
}

// nullRepRanges counts sets in a routine body that send "rep_range": null.
func nullRepRanges(body []byte) int {
	var raw struct {
		Routine struct {
			Exercises []struct {
				Sets []map[string]json.RawMessage `json:"sets"`
			} `json:"exercises"`
		} `json:"routine"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return 0
	}
	n := 0
	for _, e := range raw.Routine.Exercises {
		for _, st := range e.Sets {
			if v, ok := st["rep_range"]; ok && string(bytes.TrimSpace(v)) == "null" {
				n++
			}
		}
	}
	return n
}

func decodeBody(r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v) == nil
}

func (s *Server) now() string {
	return time.Date(2024, 1, 1, 0, 0, s.nextRoutine+s.routineWrites, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
}

// jsonNum writes v as a JSON number; in quirk mode whole numbers get ".0".
func jsonNum(v float64, quirks bool) json.RawMessage {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if quirks && !strings.Contains(s, ".") {
		s += ".0"
	}
	return json.RawMessage(s)
}

func (s *Server) routineJSON(r Routine) map[string]any {
	q := s.routineQuirks
	// opt renders an optional number: null normally, 0 in quirk mode.
	opt := func(v *float64) any {
		switch {
		case v != nil:
			return jsonNum(*v, q)
		case q:
			return jsonNum(0, q)
		}
		return nil
	}
	optInt := func(v *int) any {
		if v == nil {
			return opt(nil)
		}
		f := float64(*v)
		return opt(&f)
	}
	exs := make([]any, len(r.Exercises))
	for i, e := range r.Exercises {
		sets := make([]any, len(e.Sets))
		for j, st := range e.Sets {
			var rr any
			switch {
			case st.RepRange != nil:
				rr = map[string]any{"start": opt(st.RepRange.Start), "end": opt(st.RepRange.End)}
			case q:
				rr = map[string]any{"start": jsonNum(0, q), "end": jsonNum(0, q)}
			}
			sets[j] = map[string]any{
				"index": j, "type": st.Type, "weight_kg": opt(st.WeightKg), "reps": optInt(st.Reps),
				"rep_range": rr, "distance_meters": optInt(st.DistanceMeters),
				"duration_seconds": optInt(st.DurationSeconds), "custom_metric": opt(st.CustomMetric),
			}
		}
		notes := make([]map[string]any, len(e.Notes))
		for k, n := range e.Notes {
			notes[k] = map[string]any{
				"id":         fmt.Sprintf("00000000-0000-4000-8000-%012d", 900000+i*100+k),
				"content":    n,
				"created_at": r.UpdatedAt,
			}
		}
		var joined any
		if len(e.Notes) > 0 {
			joined = strings.Join(e.Notes, "\n")
		} else if q {
			joined = ""
		}
		title := ""
		for _, t := range s.templates {
			if t.ID == e.ExerciseTemplateID {
				title = t.Title
			}
		}
		exs[i] = map[string]any{
			"index": i, "title": title, "rest_seconds": optInt(e.RestSeconds), "notes": joined,
			"pinned_notes": notes, "exercise_template_id": e.ExerciseTemplateID,
			"superset_id": e.SupersetID, "sets": sets,
		}
	}
	var folder any
	if r.FolderID != nil {
		folder = *r.FolderID
	}
	return map[string]any{
		"id": r.ID, "title": r.Title, "folder_id": folder,
		"updated_at": r.UpdatedAt, "created_at": r.CreatedAt, "exercises": exs,
	}
}

func (s *Server) writeRoutine(w http.ResponseWriter, status int, r Routine) {
	// Marshal without HTML escaping so titles stay readable; RawMessage
	// numbers are written verbatim.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"routine": s.routineJSON(r)})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// routineRoutes: list, POST, GET by id and PUT. There is no DELETE route, so
// DELETE answers 405 from the mux, as the real API does.
func (s *Server) routineRoutes() {
	// Real API: default and maximum pageSize are both 10.
	s.mux.HandleFunc("GET /v1/routines", func(w http.ResponseWriter, r *http.Request) {
		page, size, ok := pageParams(w, r, 10, 10)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		lo, hi, pageCount := paginate(len(s.routines), page, size)
		items := []any{}
		for _, rt := range s.routines[lo:hi] {
			items = append(items, s.routineJSON(rt))
		}
		writeJSON(w, http.StatusOK, map[string]any{"page": page, "page_count": pageCount, "routines": items})
	})

	s.mux.HandleFunc("POST /v1/routines", func(w http.ResponseWriter, r *http.Request) {
		var in routineInput
		if !decodeBody(r, &in) {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		rt, msg := s.validateRoutine(in)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		s.nextRoutine++
		rt.ID = fmt.Sprintf("00000000-0000-4000-8000-%012d", 500000+s.nextRoutine)
		rt.CreatedAt = s.now()
		rt.UpdatedAt = rt.CreatedAt
		s.routines = append(s.routines, rt)
		s.writeRoutine(w, http.StatusCreated, rt)
	})

	s.mux.HandleFunc("GET /v1/routines/{routineId}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, rt := range s.routines {
			if rt.ID == r.PathValue("routineId") {
				s.writeRoutine(w, http.StatusOK, rt)
				return
			}
		}
		writeError(w, http.StatusNotFound, "Routine not found")
	})

	s.mux.HandleFunc("PUT /v1/routines/{routineId}", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		// Like the live API (2026-12-19): PUT rejects "rep_range": null even
		// though the OpenAPI document marks it nullable. POST accepts it.
		if n := nullRepRanges(body); n > 0 {
			writeError(w, http.StatusBadRequest, strings.TrimSpace(strings.Repeat("Expected object, received null. ", n)))
			return
		}
		var in routineInput
		if json.Unmarshal(body, &in) != nil {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.routines {
			if s.routines[i].ID != r.PathValue("routineId") {
				continue
			}
			rt, msg := s.validateRoutine(in)
			if msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
			// A full replace: exercises not in the body are gone.
			rt.ID, rt.CreatedAt = s.routines[i].ID, s.routines[i].CreatedAt
			s.routineWrites++
			rt.UpdatedAt = s.now()
			s.routines[i] = rt
			s.writeRoutine(w, http.StatusOK, rt)
			return
		}
		writeError(w, http.StatusNotFound, "Routine doesn't exist or doesn't belong to the user")
	})
}
