package fakehevy

import (
	"fmt"
	"net/http"
)

// Template is an exercise template. Custom templates created through the API
// can never be deleted (milestone 5 adds the POST route).
type Template struct {
	ID                    string   `json:"id"`
	Title                 string   `json:"title"`
	Type                  string   `json:"type"`
	PrimaryMuscleGroup    string   `json:"primary_muscle_group"`
	SecondaryMuscleGroups []string `json:"secondary_muscle_groups"`
	Equipment             string   `json:"equipment"`
	IsCustom              bool     `json:"is_custom"`
	ThumbnailURL          *string  `json:"thumbnail_url"`
}

// DefaultTemplates is a small, fixed set covering several types, muscle
// groups and equipment, and one custom exercise.
func DefaultTemplates() []Template {
	return []Template{
		{ID: "TEST0001", Title: "Bench Press (Barbell)", Type: "weight_reps", PrimaryMuscleGroup: "chest", SecondaryMuscleGroups: []string{"triceps", "shoulders"}, Equipment: "barbell"},
		{ID: "TEST0002", Title: "Squat (Barbell)", Type: "weight_reps", PrimaryMuscleGroup: "quadriceps", SecondaryMuscleGroups: []string{"glutes", "hamstrings"}, Equipment: "barbell"},
		{ID: "TEST0003", Title: "Deadlift (Barbell)", Type: "weight_reps", PrimaryMuscleGroup: "lower_back", SecondaryMuscleGroups: []string{"glutes", "hamstrings"}, Equipment: "barbell"},
		{ID: "TEST0004", Title: "Bicep Curl (Dumbbell)", Type: "weight_reps", PrimaryMuscleGroup: "biceps", SecondaryMuscleGroups: []string{}, Equipment: "dumbbell"},
		{ID: "TEST0005", Title: "Pull Up", Type: "bodyweight_reps", PrimaryMuscleGroup: "lats", SecondaryMuscleGroups: []string{"biceps"}, Equipment: "none"},
		{ID: "TEST0006", Title: "Plank", Type: "duration", PrimaryMuscleGroup: "abdominals", SecondaryMuscleGroups: []string{}, Equipment: "none"},
		{ID: "TEST0007", Title: "Running (Treadmill)", Type: "distance_duration", PrimaryMuscleGroup: "cardio", SecondaryMuscleGroups: []string{}, Equipment: "machine"},
		{ID: "TEST0008", Title: "Leg Press (Machine)", Type: "weight_reps", PrimaryMuscleGroup: "quadriceps", SecondaryMuscleGroups: []string{"glutes"}, Equipment: "machine"},
		{ID: "TEST0009", Title: "Overhead Press (Barbell)", Type: "weight_reps", PrimaryMuscleGroup: "shoulders", SecondaryMuscleGroups: []string{"triceps"}, Equipment: "barbell"},
		{ID: "TEST0010", Title: "Bench Press (Dumbbell)", Type: "weight_reps", PrimaryMuscleGroup: "chest", SecondaryMuscleGroups: []string{"triceps"}, Equipment: "dumbbell"},
		{ID: "TEST0011", Title: "tfacc-Custom Cable Thing", Type: "weight_reps", PrimaryMuscleGroup: "other", SecondaryMuscleGroups: []string{}, Equipment: "other", IsCustom: true},
	}
}

// ManyTemplates generates n distinct templates (for pagination tests).
func ManyTemplates(n int) []Template {
	out := make([]Template, n)
	for i := range out {
		out[i] = Template{
			ID:                    fmt.Sprintf("GEN%05d", i),
			Title:                 fmt.Sprintf("Generated Exercise %03d", i),
			Type:                  "weight_reps",
			PrimaryMuscleGroup:    "other",
			SecondaryMuscleGroups: []string{},
			Equipment:             "other",
		}
	}
	return out
}

func (s *Server) templateRoutes() {
	// Real API: default and maximum pageSize are both 100.
	s.mux.HandleFunc("GET /v1/exercise_templates", func(w http.ResponseWriter, r *http.Request) {
		page, size, ok := pageParams(w, r, 100, 100)
		if !ok {
			return
		}
		s.mu.Lock()
		all := s.templates
		s.mu.Unlock()
		lo, hi, pageCount := paginate(len(all), page, size)
		writeJSON(w, http.StatusOK, map[string]any{
			"page":               page,
			"page_count":         pageCount,
			"exercise_templates": all[lo:hi],
		})
	})
	s.mux.HandleFunc("GET /v1/exercise_templates/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, t := range s.templates {
			if t.ID == id {
				writeJSON(w, http.StatusOK, t)
				return
			}
		}
		writeError(w, http.StatusNotFound, "Exercise template not found")
	})
}
