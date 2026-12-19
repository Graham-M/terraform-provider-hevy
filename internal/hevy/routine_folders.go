package hevy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// RoutineFolderMaxPageSize is the maximum page size of GET /v1/routine_folders.
const RoutineFolderMaxPageSize = 10

// RoutineFolder is a routine folder. ID is the API's number rendered as a
// string.
type RoutineFolder struct {
	ID    string
	Index int64
	Title string
}

// The generated types declare folder ids as float32, which silently loses
// precision above 2^24, so responses are decoded here with exact numbers.
type wireFolder struct {
	ID    json.Number `json:"id"`
	Index json.Number `json:"index"`
	Title string      `json:"title"`
}

func (w wireFolder) convert() (RoutineFolder, error) {
	if w.ID == "" {
		return RoutineFolder{}, fmt.Errorf("hevy: routine folder has no id")
	}
	id, err := strconv.ParseInt(w.ID.String(), 10, 64)
	if err != nil {
		return RoutineFolder{}, fmt.Errorf("hevy: routine folder id %q is not an integer", w.ID)
	}
	var idx int64
	if w.Index != "" {
		if idx, err = strconv.ParseInt(w.Index.String(), 10, 64); err != nil {
			return RoutineFolder{}, fmt.Errorf("hevy: routine folder index %q is not an integer", w.Index)
		}
	}
	return RoutineFolder{ID: strconv.FormatInt(id, 10), Index: idx, Title: w.Title}, nil
}

// CreateRoutineFolder calls POST /v1/routine_folders. The new folder is
// created at index 0 and pushes the others down.
func (c *Client) CreateRoutineFolder(ctx context.Context, title string) (*RoutineFolder, error) {
	body := api.PostV1RoutineFoldersJSONRequestBody{RoutineFolder: &struct {
		Title *string `json:"title,omitempty"`
	}{Title: &title}}
	resp, err := c.api.PostV1RoutineFoldersWithResponse(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("hevy: create routine folder: %w", err)
	}
	if resp.StatusCode() != http.StatusCreated && resp.StatusCode() != http.StatusOK {
		return nil, apiError(resp.HTTPResponse, resp.Body)
	}
	var w wireFolder
	if err := json.Unmarshal(resp.Body, &w); err != nil {
		return nil, fmt.Errorf("hevy: create routine folder: bad response: %w", err)
	}
	f, err := w.convert()
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// GetRoutineFolder calls GET /v1/routine_folders/{id}. A 404 satisfies
// errors.Is(err, ErrNotFound).
func (c *Client) GetRoutineFolder(ctx context.Context, id string) (*RoutineFolder, error) {
	resp, err := c.api.GetV1RoutineFoldersFolderIdWithResponse(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("hevy: get routine folder: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apiError(resp.HTTPResponse, resp.Body)
	}
	var w wireFolder
	if err := json.Unmarshal(resp.Body, &w); err != nil {
		return nil, fmt.Errorf("hevy: get routine folder: bad response: %w", err)
	}
	f, err := w.convert()
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// ListRoutineFoldersPage fetches one page of GET /v1/routine_folders.
func (c *Client) ListRoutineFoldersPage(ctx context.Context, page, pageSize int) (items []RoutineFolder, pageCount int, err error) {
	resp, err := c.api.GetV1RoutineFoldersWithResponse(ctx, &api.GetV1RoutineFoldersParams{Page: &page, PageSize: &pageSize})
	if err != nil {
		return nil, 0, fmt.Errorf("hevy: list routine folders (page %d): %w", page, err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, 0, apiError(resp.HTTPResponse, resp.Body)
	}
	var w struct {
		PageCount      int          `json:"page_count"`
		RoutineFolders []wireFolder `json:"routine_folders"`
	}
	if err := json.Unmarshal(resp.Body, &w); err != nil {
		return nil, 0, fmt.Errorf("hevy: list routine folders (page %d): bad response: %w", page, err)
	}
	for _, wf := range w.RoutineFolders {
		f, err := wf.convert()
		if err != nil {
			return nil, 0, err
		}
		items = append(items, f)
	}
	return items, w.PageCount, nil
}

// ListRoutineFolders returns every routine folder (all pages).
func (c *Client) ListRoutineFolders(ctx context.Context) ([]RoutineFolder, error) {
	return Paginate(ctx, func(ctx context.Context, page int) ([]RoutineFolder, int, error) {
		return c.ListRoutineFoldersPage(ctx, page, RoutineFolderMaxPageSize)
	})
}
