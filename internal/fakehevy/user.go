package fakehevy

import "net/http"

// User is the account the fake pretends to be.
type User struct {
	ID, Username, Name, URL, WeightUnit, DistanceUnit string
	IsPro                                             bool
}

// DefaultUser is an obviously fake account.
func DefaultUser() User {
	return User{
		ID:           "00000000-0000-4000-8000-000000000000",
		Username:     "tf-test",
		Name:         "Terraform Test",
		URL:          "https://hevy.com/user/tf-test",
		WeightUnit:   "kg",
		DistanceUnit: "kilometers",
		IsPro:        true,
	}
}

func (s *Server) userRoutes() {
	s.mux.HandleFunc("GET /v1/user/info", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		u := s.user
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
			"id":            u.ID,
			"username":      u.Username,
			"name":          u.Name,
			"url":           u.URL,
			"weight_unit":   u.WeightUnit,
			"distance_unit": u.DistanceUnit,
			"is_pro":        u.IsPro,
		}})
	})
}
