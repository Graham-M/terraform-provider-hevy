package fakehevy

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// BodyMeasurement mirrors the OpenAPI BodyMeasurement schema: every value is
// nullable and always present in responses.
type BodyMeasurement struct {
	Date           string   `json:"date"`
	WeightKg       *float64 `json:"weight_kg"`
	LeanMassKg     *float64 `json:"lean_mass_kg"`
	FatPercent     *float64 `json:"fat_percent"`
	NeckCm         *float64 `json:"neck_cm"`
	ShoulderCm     *float64 `json:"shoulder_cm"`
	ChestCm        *float64 `json:"chest_cm"`
	LeftBicepCm    *float64 `json:"left_bicep_cm"`
	RightBicepCm   *float64 `json:"right_bicep_cm"`
	LeftForearmCm  *float64 `json:"left_forearm_cm"`
	RightForearmCm *float64 `json:"right_forearm_cm"`
	Abdomen        *float64 `json:"abdomen"`
	Waist          *float64 `json:"waist"`
	Hips           *float64 `json:"hips"`
	LeftThigh      *float64 `json:"left_thigh"`
	RightThigh     *float64 `json:"right_thigh"`
	LeftCalf       *float64 `json:"left_calf"`
	RightCalf      *float64 `json:"right_calf"`
	// PictureURL is read-only: requests cannot set it.
	PictureURL *string `json:"picture_url"`
}

// BodyMeasurements returns a copy of every entry, newest date first.
func (s *Server) BodyMeasurements() []BodyMeasurement {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.measurementList()
}

func (s *Server) measurementList() []BodyMeasurement {
	out := make([]BodyMeasurement, 0, len(s.measurements))
	for _, m := range s.measurements {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}

// AddBodyMeasurement seeds (or overwrites) an entry directly.
func (s *Server) AddBodyMeasurement(m BodyMeasurement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.measurements == nil {
		s.measurements = map[string]BodyMeasurement{}
	}
	s.measurements[m.Date] = m
}

// RemoveBodyMeasurement deletes an entry behind the provider's back (the real
// API has no DELETE). It reports whether the date existed.
func (s *Server) RemoveBodyMeasurement(date string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.measurements[date]
	delete(s.measurements, date)
	return ok
}

func validDate(d string) bool {
	_, err := time.Parse(time.DateOnly, d)
	return err == nil
}

// measurementRoutes: list, POST (201, empty body, 409 on an existing date),
// GET and PUT by date. PUT overwrites every field (omitted ones become null)
// and answers 200 with no body. No DELETE route.
func (s *Server) measurementRoutes() {
	// Real API: default and maximum pageSize are both 10.
	s.mux.HandleFunc("GET /v1/body_measurements", func(w http.ResponseWriter, r *http.Request) {
		page, size, ok := pageParams(w, r, 10, 10)
		if !ok {
			return
		}
		s.mu.Lock()
		all := s.measurementList()
		s.mu.Unlock()
		lo, hi, pageCount := paginate(len(all), page, size)
		writeJSON(w, http.StatusOK, map[string]any{"page": page, "page_count": pageCount, "body_measurements": all[lo:hi]})
	})

	s.mux.HandleFunc("POST /v1/body_measurements", func(w http.ResponseWriter, r *http.Request) {
		var m BodyMeasurement
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil || !validDate(m.Date) {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		m.PictureURL = nil
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, exists := s.measurements[m.Date]; exists {
			writeError(w, http.StatusConflict, "A body measurement for this date already exists")
			return
		}
		if s.measurements == nil {
			s.measurements = map[string]BodyMeasurement{}
		}
		s.measurements[m.Date] = m
		w.WriteHeader(http.StatusCreated)
	})

	s.mux.HandleFunc("GET /v1/body_measurements/{date}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		m, ok := s.measurements[r.PathValue("date")]
		s.mu.Unlock()
		if !ok {
			writeError(w, http.StatusNotFound, "Body measurement not found")
			return
		}
		writeJSON(w, http.StatusOK, m)
	})

	s.mux.HandleFunc("PUT /v1/body_measurements/{date}", func(w http.ResponseWriter, r *http.Request) {
		date := r.PathValue("date")
		var m BodyMeasurement
		if !validDate(date) {
			writeError(w, http.StatusBadRequest, "Invalid date")
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		old, ok := s.measurements[date]
		if !ok {
			writeError(w, http.StatusNotFound, "No body measurement for this date")
			return
		}
		m.Date, m.PictureURL = date, old.PictureURL // overwrite everything else
		s.measurements[date] = m
		w.WriteHeader(http.StatusOK)
	})
}
