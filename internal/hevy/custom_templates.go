package hevy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// CustomExercise is the body of POST /v1/exercise_templates.
type CustomExercise struct {
	Title             string
	ExerciseType      string
	EquipmentCategory string
	MuscleGroup       string
	OtherMuscles      []string
}

// CreateExerciseTemplate calls POST /v1/exercise_templates and returns the
// new template's id as a string. The document says the response is
// {"id": <integer>} while every other template id is a string, so both a JSON
// number and a JSON string are accepted. The template cache is dropped, since
// it no longer lists every template.
func (c *Client) CreateExerciseTemplate(ctx context.Context, in CustomExercise) (string, error) {
	other := in.OtherMuscles
	if other == nil {
		other = []string{}
	}
	body := map[string]any{"exercise": map[string]any{
		"title": in.Title, "exercise_type": in.ExerciseType, "equipment_category": in.EquipmentCategory,
		"muscle_group": in.MuscleGroup, "other_muscles": other,
	}}
	resp, raw, err := readCall("create exercise template")(c.api.PostV1ExerciseTemplatesWithBody(ctx, "application/json", marshalBody(body)))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", apiError(resp, raw)
	}
	c.InvalidateTemplates()
	var w struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return "", fmt.Errorf("hevy: create exercise template: bad response: %w", err)
	}
	return parseLooseID(w.ID)
}

// parseLooseID reads an id that may be a JSON string or a JSON integer.
func parseLooseID(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s, nil
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil && n != "" {
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return strconv.FormatInt(i, 10), nil
		}
	}
	return "", fmt.Errorf("hevy: create exercise template: response has no usable id (got %s)", string(raw))
}

// InvalidateTemplates drops the cached template list so the next Templates
// call reloads it.
func (c *Client) InvalidateTemplates() {
	c.templates.mu.Lock()
	c.templates.loaded = nil
	c.templates.mu.Unlock()
}
