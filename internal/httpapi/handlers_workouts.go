package httpapi

import (
	"net/http"
	"strings"
	"time"

	"workout-assistant/internal/domain"
	"workout-assistant/internal/store"
)

func (s *Server) history(w http.ResponseWriter, r *http.Request, user identity) {
	var before *store.HistoryCursor
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		parts := strings.Split(cursor, ",")
		if len(parts) != 3 || !validDate(parts[0]) || !uuidV4.MatchString(parts[2]) {
			fail(w, http.StatusBadRequest, "invalid_request", "Некорректная граница истории.", nil)
			return
		}
		started, err := time.Parse(time.RFC3339Nano, parts[1])
		if err != nil {
			fail(w, http.StatusBadRequest, "invalid_request", "Некорректная граница истории.", nil)
			return
		}
		before = &store.HistoryCursor{Date: parts[0], StartedAt: started, ID: parts[2]}
	}
	workouts, more, err := s.store.History(r.Context(), user.id, before)
	if err != nil {
		s.storeError(w, err)
		return
	}
	data(w, struct {
		Workouts []domain.Workout `json:"workouts"`
		More     bool             `json:"more"`
	}{Workouts: workouts, More: more})
}
