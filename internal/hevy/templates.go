package hevy

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// Template is an exercise template with the API's optional fields
// flattened to plain values (absent and null both become the zero value).
type Template struct {
	ID                    string
	Title                 string
	Type                  string
	PrimaryMuscleGroup    string
	SecondaryMuscleGroups []string
	Equipment             string
	IsCustom              bool
	ThumbnailURL          string
}

func convertTemplate(t *api.ExerciseTemplate) Template {
	out := Template{
		ID:                 deref(t.Id),
		Title:              deref(t.Title),
		Type:               deref(t.Type),
		PrimaryMuscleGroup: deref(t.PrimaryMuscleGroup),
		IsCustom:           deref(t.IsCustom),
		ThumbnailURL:       deref(t.ThumbnailUrl),
		// Never nil, so state and plans never flip between null and [].
		SecondaryMuscleGroups: append([]string{}, deref(t.SecondaryMuscleGroups)...),
	}
	if t.Equipment != nil {
		out.Equipment = string(*t.Equipment)
	}
	return out
}

// ListExerciseTemplatesPage fetches one page of GET /v1/exercise_templates.
func (c *Client) ListExerciseTemplatesPage(ctx context.Context, page, pageSize int) (items []Template, pageCount int, err error) {
	resp, err := c.api.GetV1ExerciseTemplatesWithResponse(ctx, &api.GetV1ExerciseTemplatesParams{Page: &page, PageSize: &pageSize})
	if err != nil {
		return nil, 0, fmt.Errorf("hevy: list exercise templates (page %d): %w", page, err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, 0, apiError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON200 == nil {
		return nil, 0, fmt.Errorf("hevy: list exercise templates (page %d): empty response", page)
	}
	for _, t := range deref(resp.JSON200.ExerciseTemplates) {
		items = append(items, convertTemplate(&t))
	}
	return items, deref(resp.JSON200.PageCount), nil
}

// ListExerciseTemplates fetches every exercise template, bypassing the cache.
func (c *Client) ListExerciseTemplates(ctx context.Context) ([]Template, error) {
	return Paginate(ctx, func(ctx context.Context, page int) ([]Template, int, error) {
		return c.ListExerciseTemplatesPage(ctx, page, DefaultTemplatePageSize)
	})
}

// GetExerciseTemplate fetches one template by id (not cached). A missing
// template yields an error for which errors.Is(err, ErrNotFound) is true.
func (c *Client) GetExerciseTemplate(ctx context.Context, id string) (*Template, error) {
	resp, err := c.api.GetV1ExerciseTemplatesExerciseTemplateIdWithResponse(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("hevy: get exercise template %q: %w", id, err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apiError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hevy: get exercise template %q: empty response", id)
	}
	t := convertTemplate(resp.JSON200)
	return &t, nil
}

// Templates is the full exercise template list indexed by id and by
// lower-cased title. There is no server-side search, so everything is
// loaded once per Client.
type Templates struct {
	all     []Template
	byID    map[string]int
	byTitle map[string][]int
}

func newTemplates(all []Template) *Templates {
	t := &Templates{all: all, byID: make(map[string]int, len(all)), byTitle: make(map[string][]int, len(all))}
	for i, e := range all {
		t.byID[e.ID] = i
		k := normalizeTitle(e.Title)
		t.byTitle[k] = append(t.byTitle[k], i)
	}
	return t
}

func normalizeTitle(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// All returns every template in the order the API listed them.
func (t *Templates) All() []Template { return t.all }

// ByID looks a template up by exact id.
func (t *Templates) ByID(id string) (Template, bool) {
	i, ok := t.byID[id]
	if !ok {
		return Template{}, false
	}
	return t.all[i], true
}

// ByTitle returns every template whose title equals title, ignoring case and
// surrounding whitespace. More than one match is possible (a custom exercise
// may share a title with a built-in one).
func (t *Templates) ByTitle(title string) []Template {
	idx := t.byTitle[normalizeTitle(title)]
	out := make([]Template, len(idx))
	for i, j := range idx {
		out[i] = t.all[j]
	}
	return out
}

type templateCache struct {
	mu     sync.Mutex
	loaded *Templates
	loads  int
}

// Templates returns the cached template index, loading it on first use.
// Concurrent callers share a single load. A failed load is not cached, so a
// later call tries again (each load already includes HTTP-level retries).
func (c *Client) Templates(ctx context.Context) (*Templates, error) {
	c.templates.mu.Lock()
	defer c.templates.mu.Unlock()
	if c.templates.loaded != nil {
		return c.templates.loaded, nil
	}
	all, err := c.ListExerciseTemplates(ctx)
	if err != nil {
		return nil, err
	}
	c.templates.loads++
	c.templates.loaded = newTemplates(all)
	return c.templates.loaded, nil
}
