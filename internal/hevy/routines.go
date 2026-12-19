package hevy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// The generated client declares every JSON number as float32, which cannot
// hold 62.3 or a large folder id exactly. Routine requests are therefore
// marshalled and responses decoded by hand, with float64 and exact integers.

// RepRange is a rep target range of a set. Both ends are set when sending.
type RepRange struct {
	Start, End *int64
}

// RoutineSet is one set of a routine exercise. A nil pointer is "not set" (JSON null).
type RoutineSet struct {
	Type            string
	WeightKg        *float64
	Reps            *int64
	DistanceMeters  *int64
	DurationSeconds *int64
	CustomMetric    *float64
	RepRange        *RepRange
}

// RoutineExercise is one exercise of a routine. Notes is "" when there are none.
type RoutineExercise struct {
	TemplateID  string
	SupersetID  *int64
	RestSeconds *int64
	Notes       string
	Sets        []RoutineSet
}

// Routine is a routine as sent to and returned by the API. Exercises and
// sets are in order.
type Routine struct {
	ID       string
	Title    string
	FolderID *int64 // nil: the default "My Routines" folder
	// Notes is nil when the response has no routine notes (the documented
	// Routine schema has none), so callers must keep what they sent.
	Notes     *string
	Exercises []RoutineExercise
}

// ---- requests ----

type wireRepRangeReq struct {
	Start *int64 `json:"start"`
	End   *int64 `json:"end"`
}

type wireSetReq struct {
	Type            string   `json:"type"`
	WeightKg        *float64 `json:"weight_kg"`
	Reps            *int64   `json:"reps"`
	DistanceMeters  *int64   `json:"distance_meters"`
	DurationSeconds *int64   `json:"duration_seconds"`
	CustomMetric    *float64 `json:"custom_metric"`
	// The OpenAPI document marks rep_range nullable, but the live PUT
	// /v1/routines/{id} rejects null with "Expected object, received null"
	// (POST accepts it), so leave it out when unset.
	RepRange *wireRepRangeReq `json:"rep_range,omitempty"`
}

type wireNoteReq struct {
	Content string `json:"content"`
}

type wireExerciseReq struct {
	TemplateID  string        `json:"exercise_template_id"`
	SupersetID  *int64        `json:"superset_id"`
	RestSeconds *int64        `json:"rest_seconds"`
	PinnedNotes []wireNoteReq `json:"pinned_notes"` // always an array: [] removes notes
	Sets        []wireSetReq  `json:"sets"`
}

func exercisesReq(in []RoutineExercise) []wireExerciseReq {
	out := make([]wireExerciseReq, len(in))
	for i, e := range in {
		we := wireExerciseReq{
			TemplateID: e.TemplateID, SupersetID: e.SupersetID, RestSeconds: e.RestSeconds,
			PinnedNotes: []wireNoteReq{}, Sets: make([]wireSetReq, len(e.Sets)),
		}
		if e.Notes != "" {
			we.PinnedNotes = append(we.PinnedNotes, wireNoteReq{Content: e.Notes})
		}
		for j, s := range e.Sets {
			ws := wireSetReq{Type: s.Type, WeightKg: s.WeightKg, Reps: s.Reps, DistanceMeters: s.DistanceMeters,
				DurationSeconds: s.DurationSeconds, CustomMetric: s.CustomMetric}
			if s.RepRange != nil {
				ws.RepRange = &wireRepRangeReq{Start: s.RepRange.Start, End: s.RepRange.End}
			}
			we.Sets[j] = ws
		}
		out[i] = we
	}
	return out
}

// postRoutineBody is the POST body. The documented POST schema does not allow
// a null routine note, so it is omitted when empty.
type postRoutineBody struct {
	Routine struct {
		Title     string            `json:"title"`
		FolderID  *int64            `json:"folder_id"`
		Notes     *string           `json:"notes,omitempty"`
		Exercises []wireExerciseReq `json:"exercises"`
	} `json:"routine"`
}

// putRoutineBody is the PUT body. PUT replaces the routine, so the note is
// sent as an explicit null when unset.
type putRoutineBody struct {
	Routine struct {
		Title     string            `json:"title"`
		FolderID  *int64            `json:"folder_id"`
		Notes     *string           `json:"notes"`
		Exercises []wireExerciseReq `json:"exercises"`
	} `json:"routine"`
}

func nonEmpty(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// ---- responses ----

// num is a JSON number that tolerates null, "" and numbers written as
// strings, keeping the text so integers and floats are both exact.
type num string

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*n = ""
		return nil
	}
	*n = num(strings.TrimSpace(strings.Trim(s, `"`)))
	return nil
}

func (n num) float(what string) (*float64, error) {
	if n == "" {
		return nil, nil
	}
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%s: %q is not a number", what, string(n))
	}
	return &f, nil
}

func (n num) int(what string) (*int64, error) {
	if n == "" {
		return nil, nil
	}
	if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
		return &i, nil
	}
	f, err := n.float(what)
	if err != nil {
		return nil, err
	}
	if *f != math.Trunc(*f) || math.Abs(*f) > 1<<53 {
		return nil, fmt.Errorf("%s: %q is not a whole number", what, string(n))
	}
	i := int64(*f)
	return &i, nil
}

type wireRepRange struct {
	Start num `json:"start"`
	End   num `json:"end"`
}

type wireSet struct {
	Index           num           `json:"index"`
	Type            string        `json:"type"`
	WeightKg        num           `json:"weight_kg"`
	Reps            num           `json:"reps"`
	DistanceMeters  num           `json:"distance_meters"`
	DurationSeconds num           `json:"duration_seconds"`
	CustomMetric    num           `json:"custom_metric"`
	RepRange        *wireRepRange `json:"rep_range"`
}

type wireExercise struct {
	Index       num     `json:"index"`
	TemplateID  string  `json:"exercise_template_id"`
	SupersetID  num     `json:"superset_id"`
	RestSeconds num     `json:"rest_seconds"`
	Notes       *string `json:"notes"`
	PinnedNotes []struct {
		Content string `json:"content"`
	} `json:"pinned_notes"`
	Sets []wireSet `json:"sets"`
}

type wireRoutine struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	FolderID  num             `json:"folder_id"`
	Notes     json.RawMessage `json:"notes"`
	Exercises []wireExercise  `json:"exercises"`
}

// sortByIndex orders items by the API's index field when every item has a
// valid one; otherwise the array order stands.
func sortByIndex[T any](items []T, idx func(T) num) {
	keys := make(map[num]float64, len(items))
	for _, it := range items {
		f, err := idx(it).float("index")
		if err != nil || f == nil {
			return
		}
		keys[idx(it)] = *f
	}
	sort.SliceStable(items, func(a, b int) bool { return keys[idx(items[a])] < keys[idx(items[b])] })
}

func (w wireRoutine) convert() (*Routine, error) {
	if w.ID == "" {
		return nil, fmt.Errorf("hevy: routine has no id")
	}
	r := &Routine{ID: w.ID, Title: w.Title}
	var err error
	if r.FolderID, err = w.FolderID.int("folder_id"); err != nil {
		return nil, fmt.Errorf("hevy: routine %s: %w", w.ID, err)
	}
	if len(w.Notes) > 0 {
		var s *string
		if err := json.Unmarshal(w.Notes, &s); err != nil {
			return nil, fmt.Errorf("hevy: routine %s: notes: %w", w.ID, err)
		}
		if s == nil {
			e := ""
			s = &e
		}
		r.Notes = s
	}
	sortByIndex(w.Exercises, func(e wireExercise) num { return e.Index })
	for i := range w.Exercises {
		we := &w.Exercises[i]
		what := fmt.Sprintf("hevy: routine %s exercise %d", w.ID, i)
		e := RoutineExercise{TemplateID: we.TemplateID}
		if e.SupersetID, err = we.SupersetID.int("superset_id"); err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		if e.RestSeconds, err = we.RestSeconds.int("rest_seconds"); err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		// pinned_notes is the documented source; notes is the same text
		// joined into one string.
		if len(we.PinnedNotes) > 0 {
			parts := make([]string, len(we.PinnedNotes))
			for k, n := range we.PinnedNotes {
				parts[k] = n.Content
			}
			e.Notes = strings.Join(parts, "\n")
		} else if we.Notes != nil {
			e.Notes = *we.Notes
		}
		sortByIndex(we.Sets, func(s wireSet) num { return s.Index })
		for j := range we.Sets {
			ws := &we.Sets[j]
			what := fmt.Sprintf("%s set %d", what, j)
			s := RoutineSet{Type: ws.Type}
			if s.WeightKg, err = ws.WeightKg.float("weight_kg"); err != nil {
				return nil, fmt.Errorf("%s: %w", what, err)
			}
			if s.Reps, err = ws.Reps.int("reps"); err != nil {
				return nil, fmt.Errorf("%s: %w", what, err)
			}
			if s.DistanceMeters, err = ws.DistanceMeters.int("distance_meters"); err != nil {
				return nil, fmt.Errorf("%s: %w", what, err)
			}
			if s.DurationSeconds, err = ws.DurationSeconds.int("duration_seconds"); err != nil {
				return nil, fmt.Errorf("%s: %w", what, err)
			}
			if s.CustomMetric, err = ws.CustomMetric.float("custom_metric"); err != nil {
				return nil, fmt.Errorf("%s: %w", what, err)
			}
			if ws.RepRange != nil {
				rr := &RepRange{}
				if rr.Start, err = ws.RepRange.Start.int("rep_range.start"); err != nil {
					return nil, fmt.Errorf("%s: %w", what, err)
				}
				if rr.End, err = ws.RepRange.End.int("rep_range.end"); err != nil {
					return nil, fmt.Errorf("%s: %w", what, err)
				}
				s.RepRange = rr
			}
			e.Sets = append(e.Sets, s)
		}
		r.Exercises = append(r.Exercises, e)
	}
	return r, nil
}

// parseRoutine decodes {"routine": {...}}. Some Hevy responses are reported
// to wrap the routine in an array, so both shapes are accepted.
func parseRoutine(body []byte) (*Routine, error) {
	var env struct {
		Routine json.RawMessage `json:"routine"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("hevy: bad routine response: %w", err)
	}
	raw := bytes.TrimSpace(env.Routine)
	if len(raw) > 0 && raw[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("hevy: bad routine response: %w", err)
		}
		if len(arr) == 0 {
			return nil, fmt.Errorf("hevy: routine response has an empty routine array")
		}
		raw = arr[0]
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, fmt.Errorf("hevy: routine response has no routine object")
	}
	var w wireRoutine
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, fmt.Errorf("hevy: bad routine response: %w", err)
	}
	return w.convert()
}

// ---- calls ----

// The raw (non-WithResponse) generated calls are used because the generated
// response parsing is strict about integer fields and would fail on a
// harmless 10.0.

// routineResult reads a routine response and checks its status.
func routineResult(op string, resp *http.Response, err error, ok ...int) (*Routine, error) {
	if err != nil {
		return nil, fmt.Errorf("hevy: %s: %w", op, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("hevy: %s: reading response: %w", op, err)
	}
	for _, s := range ok {
		if resp.StatusCode == s {
			return parseRoutine(body)
		}
	}
	return nil, apiError(resp, body)
}

// CreateRoutine calls POST /v1/routines. The ID of in is ignored.
func (c *Client) CreateRoutine(ctx context.Context, in Routine) (*Routine, error) {
	var b postRoutineBody
	b.Routine.Title, b.Routine.FolderID, b.Routine.Notes = in.Title, in.FolderID, nonEmpty(in.Notes)
	b.Routine.Exercises = exercisesReq(in.Exercises)
	resp, err := c.api.PostV1RoutinesWithBody(ctx, "application/json", marshalBody(b))
	return routineResult("create routine", resp, err, http.StatusCreated, http.StatusOK)
}

// UpdateRoutine calls PUT /v1/routines/{id}. The whole routine is sent;
// anything not in in is removed. A 404 satisfies errors.Is(err, ErrNotFound).
func (c *Client) UpdateRoutine(ctx context.Context, id string, in Routine) (*Routine, error) {
	var b putRoutineBody
	b.Routine.Title, b.Routine.FolderID, b.Routine.Notes = in.Title, in.FolderID, nonEmpty(in.Notes)
	b.Routine.Exercises = exercisesReq(in.Exercises)
	resp, err := c.api.PutV1RoutinesRoutineIdWithBody(ctx, id, "application/json", marshalBody(b))
	return routineResult("update routine", resp, err, http.StatusOK)
}

// GetRoutine calls GET /v1/routines/{id}. A 404 satisfies errors.Is(err, ErrNotFound).
func (c *Client) GetRoutine(ctx context.Context, id string) (*Routine, error) {
	resp, err := c.api.GetV1RoutinesRoutineId(ctx, id)
	return routineResult("get routine", resp, err, http.StatusOK)
}

func marshalBody(v any) io.Reader {
	b, err := json.Marshal(v)
	if err != nil { // plain structs of strings and numbers cannot fail
		panic(err)
	}
	return bytes.NewReader(b)
}
