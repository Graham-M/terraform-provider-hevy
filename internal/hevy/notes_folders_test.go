package hevy_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

func TestPinnedNoteLifecycle(t *testing.T) {
	f := fakehevy.New(t)
	c := newClient(t, f.URL, &recorder{})
	ctx := context.Background()

	n, err := c.CreatePinnedNote(ctx, "TEST0001", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if n.ID == "" || n.Content != "hello" || n.ExerciseTemplateID != "TEST0001" {
		t.Fatalf("created %+v", n)
	}
	if u, err := c.UpdatePinnedNote(ctx, n.ID, "bye"); err != nil || u.Content != "bye" {
		t.Fatalf("update: %+v %v", u, err)
	}
	if g, err := c.GetPinnedNote(ctx, n.ID); err != nil || g.Content != "bye" {
		t.Fatalf("get: %+v %v", g, err)
	}
	if err := c.DeletePinnedNote(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	// Second delete and every later access are 404s that errors.Is recognises.
	if err := c.DeletePinnedNote(ctx, n.ID); !errors.Is(err, hevy.ErrNotFound) {
		t.Errorf("delete of a missing note: %v", err)
	}
	if _, err := c.UpdatePinnedNote(ctx, n.ID, "x"); !errors.Is(err, hevy.ErrNotFound) {
		t.Errorf("update of a missing note: %v", err)
	}
	if _, err := c.GetPinnedNote(ctx, n.ID); !errors.Is(err, hevy.ErrNotFound) {
		t.Errorf("get of a missing note: %v", err)
	}
}

func TestPinnedNoteFilterAndPagination(t *testing.T) {
	f := fakehevy.New(t)
	for i := range 120 {
		f.AddPinnedNote("TEST0001", fmt.Sprintf("a%d", i))
	}
	f.AddPinnedNote("TEST0002", "b")
	c := newClient(t, f.URL, &recorder{})
	all, err := c.ListPinnedNotes(context.Background(), "")
	if err != nil || len(all) != 121 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	one, err := c.ListPinnedNotes(context.Background(), "TEST0002")
	if err != nil || len(one) != 1 || one[0].Content != "b" {
		t.Fatalf("filtered: %+v %v", one, err)
	}
}

// A real server might answer the POST without a body; the note must then be
// found through the list.
func TestCreatePinnedNoteWithEmptyResponse(t *testing.T) {
	f := fakehevy.New(t)
	target, _ := url.Parse(f.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = func(resp *http.Response) error {
		if resp.Request.Method == http.MethodPost {
			// The note was created, but the answer carries no body.
			_ = resp.Body.Close()
			resp.Body = http.NoBody
			resp.ContentLength = 0
			resp.Header.Del("Content-Type")
			resp.Header.Set("Content-Length", "0")
		}
		return nil
	}
	srv := httptest.NewServer(proxy)
	t.Cleanup(srv.Close)
	c := newClient(t, srv.URL, &recorder{})
	n, err := c.CreatePinnedNote(context.Background(), "TEST0001", "found me")
	if err != nil || n.ID == "" || n.Content != "found me" {
		t.Fatalf("got %+v %v", n, err)
	}
}

func TestRoutineFolderInsertsAtIndexZero(t *testing.T) {
	f := fakehevy.New(t)
	c := newClient(t, f.URL, &recorder{})
	ctx := context.Background()
	a, err := c.CreateRoutineFolder(ctx, "A")
	if err != nil || a.Index != 0 {
		t.Fatalf("a: %+v %v", a, err)
	}
	b, err := c.CreateRoutineFolder(ctx, "B")
	if err != nil || b.Index != 0 {
		t.Fatalf("b: %+v %v", b, err)
	}
	got, err := c.GetRoutineFolder(ctx, a.ID)
	if err != nil || got.Index != 1 || got.Title != "A" {
		t.Fatalf("A should have been pushed to index 1: %+v %v", got, err)
	}
	if _, err := c.GetRoutineFolder(ctx, "999"); !errors.Is(err, hevy.ErrNotFound) {
		t.Errorf("missing folder: %v", err)
	}
}

func TestListRoutineFoldersPaginates(t *testing.T) {
	f := fakehevy.New(t)
	for i := range 25 {
		f.AddFolder(fmt.Sprintf("F%02d", i))
	}
	c := newClient(t, f.URL, &recorder{})
	all, err := c.ListRoutineFolders(context.Background())
	if err != nil || len(all) != 25 {
		t.Fatalf("got %d %v", len(all), err)
	}
	if all[0].Title != "F24" || all[0].Index != 0 || all[24].Title != "F00" || all[24].Index != 24 {
		t.Errorf("order wrong: first %+v last %+v", all[0], all[24])
	}
	if n := f.Count("GET", "/v1/routine_folders"); n != 3 {
		t.Errorf("expected 3 list requests (page size 10), got %d", n)
	}
}

// The generated client types folder ids as float32, which cannot hold ids
// above 2^24; the wrapper must not lose them.
func TestRoutineFolderLargeIDsKeepPrecision(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 123456789, "index": 3, "title": "big"}`))
	}))
	t.Cleanup(srv.Close)
	c, err := hevy.New(hevy.Options{BaseURL: srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := c.GetRoutineFolder(context.Background(), "123456789")
	if err != nil || g.ID != "123456789" || g.Index != 3 {
		t.Fatalf("got %+v %v", g, err)
	}
}
