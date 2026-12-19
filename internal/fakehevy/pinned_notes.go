package fakehevy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"
)

// PinnedNote is a note pinned to an exercise template.
type PinnedNote struct {
	ID                 string `json:"id"`
	ExerciseTemplateID string `json:"exercise_template_id"`
	Content            string `json:"content"`
	CreatedAt          string `json:"created_at"`
}

// maxNoteContent is the documented maximum length of a note, in characters.
const maxNoteContent = 10000

// PinnedNotes returns a copy of every stored pinned note, oldest first.
func (s *Server) PinnedNotes() []PinnedNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PinnedNote(nil), s.notes...)
}

// RemovePinnedNote deletes a note behind the provider's back, to simulate it
// being removed in the Hevy app. It reports whether the note existed.
func (s *Server) RemovePinnedNote(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notes {
		if n.ID == id {
			s.notes = append(s.notes[:i], s.notes[i+1:]...)
			return true
		}
	}
	return false
}

// SetPinnedNoteContent edits a note behind the provider's back, to simulate
// drift. It reports whether the note existed.
func (s *Server) SetPinnedNoteContent(id, content string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.notes {
		if s.notes[i].ID == id {
			s.notes[i].Content = content
			return true
		}
	}
	return false
}

// AddPinnedNote creates a note directly (seeding), without validation.
func (s *Server) AddPinnedNote(templateID, content string) PinnedNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.insertNote(templateID, content)
}

// insertNote appends a note with the next fake id. s.mu is held.
func (s *Server) insertNote(templateID, content string) PinnedNote {
	s.nextNote++
	n := PinnedNote{
		// Obviously fake, UUID-shaped id.
		ID:                 fmt.Sprintf("00000000-0000-4000-8000-%012d", s.nextNote),
		ExerciseTemplateID: templateID,
		Content:            content,
		CreatedAt:          time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(s.nextNote) * time.Second).Format("2006-01-02T15:04:05.000Z"),
	}
	s.notes = append(s.notes, n)
	return n
}

func validContent(c string) bool {
	n := utf8.RuneCountInString(c)
	return n >= 1 && n <= maxNoteContent
}

// pinnedNoteRoutes: full CRUD but, like the real API, no GET by id (so a GET
// on /v1/pinned_notes/{id} answers 405 from the mux).
func (s *Server) pinnedNoteRoutes() {
	// Real API: default and maximum pageSize are both 100.
	s.mux.HandleFunc("GET /v1/pinned_notes", func(w http.ResponseWriter, r *http.Request) {
		page, size, ok := pageParams(w, r, 100, 100)
		if !ok {
			return
		}
		filter := r.URL.Query().Get("exercise_template_id")
		s.mu.Lock()
		all := []PinnedNote{}
		for _, n := range s.notes {
			if filter == "" || n.ExerciseTemplateID == filter {
				all = append(all, n)
			}
		}
		s.mu.Unlock()
		lo, hi, pageCount := paginate(len(all), page, size)
		writeJSON(w, http.StatusOK, map[string]any{
			"page":         page,
			"page_count":   pageCount,
			"pinned_notes": all[lo:hi],
		})
	})

	s.mux.HandleFunc("POST /v1/pinned_notes", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PinnedNote struct {
				ExerciseTemplateID string `json:"exercise_template_id"`
				Content            string `json:"content"`
			} `json:"pinned_note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PinnedNote.ExerciseTemplateID == "" || !validContent(body.PinnedNote.Content) {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		known := false
		for _, t := range s.templates {
			if t.ID == body.PinnedNote.ExerciseTemplateID {
				known = true
			}
		}
		if !known {
			writeError(w, http.StatusBadRequest, "Exercise template not found on the account")
			return
		}
		n := s.insertNote(body.PinnedNote.ExerciseTemplateID, body.PinnedNote.Content)
		writeJSON(w, http.StatusCreated, n)
	})

	s.mux.HandleFunc("PUT /v1/pinned_notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PinnedNote struct {
				Content string `json:"content"`
			} `json:"pinned_note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !validContent(body.PinnedNote.Content) {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		id := r.PathValue("noteId")
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.notes {
			if s.notes[i].ID == id {
				s.notes[i].Content = body.PinnedNote.Content
				writeJSON(w, http.StatusOK, s.notes[i])
				return
			}
		}
		writeError(w, http.StatusNotFound, "Pinned note not found")
	})

	s.mux.HandleFunc("DELETE /v1/pinned_notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("noteId")
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.notes {
			if s.notes[i].ID == id {
				s.notes = append(s.notes[:i], s.notes[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeError(w, http.StatusNotFound, "Pinned note not found")
	})
}
