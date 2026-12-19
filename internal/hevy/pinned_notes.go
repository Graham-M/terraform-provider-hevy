package hevy

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// PinnedNoteMaxPageSize is the maximum page size of GET /v1/pinned_notes.
const PinnedNoteMaxPageSize = 100

// PinnedNote is a note pinned to an exercise template.
type PinnedNote struct {
	ID                 string
	ExerciseTemplateID string
	Content            string
	CreatedAt          string
}

func convertPinnedNote(n *api.PinnedNote) PinnedNote {
	out := PinnedNote{
		ExerciseTemplateID: deref(n.ExerciseTemplateId),
		Content:            deref(n.Content),
		CreatedAt:          deref(n.CreatedAt),
	}
	if n.Id != nil {
		out.ID = n.Id.String()
	}
	return out
}

// ListPinnedNotesPage fetches one page of GET /v1/pinned_notes. A non-empty
// templateID asks the server to filter by exercise template.
func (c *Client) ListPinnedNotesPage(ctx context.Context, templateID string, page, pageSize int) (items []PinnedNote, pageCount int, err error) {
	params := &api.GetV1PinnedNotesParams{Page: &page, PageSize: &pageSize}
	if templateID != "" {
		params.ExerciseTemplateId = &templateID
	}
	resp, err := c.api.GetV1PinnedNotesWithResponse(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("hevy: list pinned notes (page %d): %w", page, err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, 0, apiError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON200 == nil {
		return nil, 0, fmt.Errorf("hevy: list pinned notes (page %d): empty response", page)
	}
	for _, n := range deref(resp.JSON200.PinnedNotes) {
		items = append(items, convertPinnedNote(&n))
	}
	return items, deref(resp.JSON200.PageCount), nil
}

// ListPinnedNotes returns every pinned note (all pages), optionally filtered
// by exercise template.
func (c *Client) ListPinnedNotes(ctx context.Context, templateID string) ([]PinnedNote, error) {
	return Paginate(ctx, func(ctx context.Context, page int) ([]PinnedNote, int, error) {
		return c.ListPinnedNotesPage(ctx, templateID, page, PinnedNoteMaxPageSize)
	})
}

// GetPinnedNote finds a note by id. The API has no single GET for pinned
// notes, so this lists them all; a missing note returns an error that
// satisfies errors.Is(err, ErrNotFound).
func (c *Client) GetPinnedNote(ctx context.Context, id string) (*PinnedNote, error) {
	notes, err := c.ListPinnedNotes(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		if n.ID == id {
			return &n, nil
		}
	}
	return nil, &APIError{StatusCode: http.StatusNotFound, Method: http.MethodGet, Path: "/v1/pinned_notes", Body: "pinned note " + id + " not in the list"}
}

// CreatePinnedNote calls POST /v1/pinned_notes. The OpenAPI document says the
// 201 carries the created note; if a response ever comes without an id, the
// note is looked up in the list by template and content (newest match).
func (c *Client) CreatePinnedNote(ctx context.Context, templateID, content string) (*PinnedNote, error) {
	var body api.PostV1PinnedNotesJSONRequestBody
	body.PinnedNote.ExerciseTemplateId = templateID
	body.PinnedNote.Content = content
	resp, err := c.api.PostV1PinnedNotesWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("hevy: create pinned note: %w", err)
	}
	if resp.StatusCode() != http.StatusCreated && resp.StatusCode() != http.StatusOK {
		return nil, apiError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON201 != nil && resp.JSON201.Id != nil {
		n := convertPinnedNote(resp.JSON201)
		return &n, nil
	}
	notes, err := c.ListPinnedNotes(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("hevy: create pinned note: response had no id and the follow-up list failed: %w", err)
	}
	var found *PinnedNote
	for i := range notes {
		if notes[i].Content == content && (found == nil || notes[i].CreatedAt >= found.CreatedAt) {
			found = &notes[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("hevy: create pinned note: response had no id and the new note is not in the list")
	}
	return found, nil
}

// UpdatePinnedNote calls PUT /v1/pinned_notes/{id}. A 404 satisfies
// errors.Is(err, ErrNotFound).
func (c *Client) UpdatePinnedNote(ctx context.Context, id, content string) (*PinnedNote, error) {
	var body api.PutV1PinnedNotesNoteIdJSONRequestBody
	body.PinnedNote.Content = content
	resp, err := c.api.PutV1PinnedNotesNoteIdWithResponse(ctx, id, body)
	if err != nil {
		return nil, fmt.Errorf("hevy: update pinned note: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apiError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hevy: update pinned note: empty response")
	}
	n := convertPinnedNote(resp.JSON200)
	return &n, nil
}

// DeletePinnedNote calls DELETE /v1/pinned_notes/{id}. A 404 satisfies
// errors.Is(err, ErrNotFound).
func (c *Client) DeletePinnedNote(ctx context.Context, id string) error {
	resp, err := c.api.DeleteV1PinnedNotesNoteIdWithResponse(ctx, id)
	if err != nil {
		return fmt.Errorf("hevy: delete pinned note: %w", err)
	}
	if resp.StatusCode() != http.StatusNoContent && resp.StatusCode() != http.StatusOK {
		return apiError(resp.HTTPResponse, resp.Body)
	}
	return nil
}
