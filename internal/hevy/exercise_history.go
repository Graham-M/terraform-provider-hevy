package hevy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// HistorySet is one set of one past workout, as returned by
// GET /v1/exercise_history/{id} (the API returns one entry per set).
type HistorySet struct {
	WorkoutID        string
	WorkoutTitle     string
	WorkoutStartTime string // ISO 8601, as sent
	WorkoutEndTime   string
	TemplateID       string
	WeightKg         *float64
	Reps             *float64
	DistanceMeters   *float64
	DurationSeconds  *float64
	RPE              *float64
	CustomMetric     *float64
	SetType          string
}

type wireHistory struct {
	WorkoutID        string   `json:"workout_id"`
	WorkoutTitle     string   `json:"workout_title"`
	WorkoutStartTime string   `json:"workout_start_time"`
	WorkoutEndTime   string   `json:"workout_end_time"`
	TemplateID       string   `json:"exercise_template_id"`
	WeightKg         *float64 `json:"weight_kg"`
	Reps             *float64 `json:"reps"`
	DistanceMeters   *float64 `json:"distance_meters"`
	DurationSeconds  *float64 `json:"duration_seconds"`
	RPE              *float64 `json:"rpe"`
	CustomMetric     *float64 `json:"custom_metric"`
	SetType          string   `json:"set_type"`
}

// ExerciseHistory calls GET /v1/exercise_history/{exerciseTemplateId}. start
// and end are optional (zero = unbounded). The API's order is kept.
func (c *Client) ExerciseHistory(ctx context.Context, templateID string, start, end time.Time) ([]HistorySet, error) {
	var p api.GetV1ExerciseHistoryExerciseTemplateIdParams
	if !start.IsZero() {
		p.StartDate = &start
	}
	if !end.IsZero() {
		p.EndDate = &end
	}
	// The raw call: the generated response types use float32 / strict integers.
	resp, body, err := readCall("get exercise history")(c.api.GetV1ExerciseHistoryExerciseTemplateId(ctx, templateID, &p))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp, body)
	}
	var w struct {
		ExerciseHistory []wireHistory `json:"exercise_history"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("hevy: get exercise history: bad response: %w", err)
	}
	out := make([]HistorySet, 0, len(w.ExerciseHistory))
	for _, e := range w.ExerciseHistory {
		out = append(out, HistorySet(e))
	}
	return out, nil
}
