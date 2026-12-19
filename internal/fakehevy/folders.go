package fakehevy

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// Folder is a routine folder. Index is not stored: it is the folder's
// position in the list, which is how Hevy orders folders.
type Folder struct {
	ID        int    `json:"id"`
	Index     int    `json:"index"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Folders returns a copy of every folder in list order (index 0 first).
func (s *Server) Folders() []Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.folderList()
}

// folderList returns the folders with their indexes filled in. s.mu is held.
func (s *Server) folderList() []Folder {
	out := append([]Folder(nil), s.folders...)
	for i := range out {
		out[i].Index = i
	}
	return out
}

// AddFolder creates a folder directly (seeding), at index 0 like POST does.
func (s *Server) AddFolder(title string) Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.insertFolder(title)
}

// RemoveFolder deletes a folder behind the provider's back. The real API has
// no DELETE; this simulates removal in the Hevy app. It reports whether the
// folder existed.
func (s *Server) RemoveFolder(id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.folders {
		if f.ID == id {
			s.folders = append(s.folders[:i], s.folders[i+1:]...)
			return true
		}
	}
	return false
}

// insertFolder puts a new folder at index 0, pushing the others down. s.mu is held.
func (s *Server) insertFolder(title string) Folder {
	s.nextFolder++
	ts := time.Date(2024, 1, 1, 0, 0, s.nextFolder, 0, time.UTC).Format(time.RFC3339)
	f := Folder{ID: s.nextFolder, Title: title, CreatedAt: ts, UpdatedAt: ts}
	s.folders = append([]Folder{f}, s.folders...)
	f.Index = 0
	return f
}

// folderRoutes: list, POST and GET by id only. There is no PUT and no DELETE
// route, so those methods answer 405 from the mux.
func (s *Server) folderRoutes() {
	// Real API: default and maximum pageSize are both 10.
	s.mux.HandleFunc("GET /v1/routine_folders", func(w http.ResponseWriter, r *http.Request) {
		page, size, ok := pageParams(w, r, 10, 10)
		if !ok {
			return
		}
		s.mu.Lock()
		all := s.folderList()
		s.mu.Unlock()
		lo, hi, pageCount := paginate(len(all), page, size)
		writeJSON(w, http.StatusOK, map[string]any{
			"page":            page,
			"page_count":      pageCount,
			"routine_folders": all[lo:hi],
		})
	})

	s.mux.HandleFunc("POST /v1/routine_folders", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RoutineFolder *struct {
				Title string `json:"title"`
			} `json:"routine_folder"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RoutineFolder == nil || body.RoutineFolder.Title == "" {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		s.mu.Lock()
		f := s.insertFolder(body.RoutineFolder.Title)
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, f)
	})

	s.mux.HandleFunc("GET /v1/routine_folders/{folderId}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("folderId"))
		s.mu.Lock()
		all := s.folderList()
		s.mu.Unlock()
		if err == nil {
			for _, f := range all {
				if f.ID == id {
					writeJSON(w, http.StatusOK, f)
					return
				}
			}
		}
		writeError(w, http.StatusNotFound, "Routine folder not found")
	})
}
