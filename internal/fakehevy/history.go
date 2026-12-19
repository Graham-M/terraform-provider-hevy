package fakehevy

import (
	"net/http"
	"time"
)

// HistoryEntry is one set of one past workout (the real API returns one
// entry per set). Mirrors the OpenAPI ExerciseHistoryEntry schema.
type HistoryEntry struct {
	WorkoutID        string   `json:"workout_id"`
	WorkoutTitle     string   `json:"workout_title"`
	WorkoutStartTime string   `json:"workout_start_time"`
	WorkoutEndTime   string   `json:"workout_end_time"`
	TemplateID       string   `json:"exercise_template_id"`
	WeightKg         *float64 `json:"weight_kg"`
	Reps             *int     `json:"reps"`
	DistanceMeters   *int     `json:"distance_meters"`
	DurationSeconds  *int     `json:"duration_seconds"`
	RPE              *float64 `json:"rpe"`
	CustomMetric     *float64 `json:"custom_metric"`
	SetType          string   `json:"set_type"`
}

// AddHistory seeds history for a template. The entries are returned in the
// order added (the document does not say how Hevy orders them, so consumers
// must not rely on it). TemplateID is filled in.
func (s *Server) AddHistory(templateID string, entries ...HistoryEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.history == nil {
		s.history = map[string][]HistoryEntry{}
	}
	for _, e := range entries {
		e.TemplateID = templateID
		s.history[templateID] = append(s.history[templateID], e)
	}
}

// historyRoutes: GET /v1/exercise_history/{id} with optional start_date and
// end_date (ISO 8601 date-times, inclusive, matched on workout_start_time;
// 400 when malformed). Unknown templates have an empty history.
func (s *Server) historyRoutes() {
	s.mux.HandleFunc("GET /v1/exercise_history/{id}", func(w http.ResponseWriter, r *http.Request) {
		var from, to time.Time
		for q, dst := range map[string]*time.Time{"start_date": &from, "end_date": &to} {
			if v := r.URL.Query().Get(q); v != "" {
				t, err := time.Parse(time.RFC3339, v)
				if err != nil {
					writeError(w, http.StatusBadRequest, "Invalid "+q)
					return
				}
				*dst = t
			}
		}
		s.mu.Lock()
		all := append([]HistoryEntry(nil), s.history[r.PathValue("id")]...)
		s.mu.Unlock()
		out := make([]HistoryEntry, 0, len(all))
		for _, e := range all {
			t, err := time.Parse(time.RFC3339, e.WorkoutStartTime)
			if err == nil && ((!from.IsZero() && t.Before(from)) || (!to.IsZero() && t.After(to))) {
				continue
			}
			out = append(out, e)
		}
		writeJSON(w, http.StatusOK, map[string]any{"exercise_history": out})
	})
}
