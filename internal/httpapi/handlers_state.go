package httpapi

import (
	"errors"
	"net/http"

	"workout-assistant/internal/domain"
	"workout-assistant/internal/store"
)

type stateDTO struct {
	domain.State
	CSRFToken *string `json:"csrfToken"`
}

func (s *Server) state(w http.ResponseWriter, r *http.Request, user identity) {
	state, err := s.store.State(r.Context(), user.id, s.now())
	if err != nil {
		s.storeError(w, err)
		return
	}
	data(w, stateDTO{State: state, CSRFToken: user.csrf})
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request, user identity) {
	var input struct {
		Operations []operationDTO `json:"operations"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if len(input.Operations) < 1 || len(input.Operations) > 100 {
		fail(w, http.StatusUnprocessableEntity, "validation_failed", "Запрос должен содержать от 1 до 100 изменений.",
			map[string]string{"operations": "out_of_range"})
		return
	}
	operations := make([]store.Mutation, 0, len(input.Operations))
	for _, input := range input.Operations {
		op, invalidField := parseMutation(input)
		if invalidField != "" {
			fields := map[string]string{invalidField: "invalid"}
			if uuidV4.MatchString(input.OpID) {
				fields["operation"] = input.OpID
			}
			fail(w, http.StatusUnprocessableEntity, "validation_failed", "Проверьте поля изменения.", fields)
			return
		}
		operations = append(operations, op)
	}
	applied, state, err := s.store.Sync(r.Context(), user.id, operations, s.now())
	if err != nil {
		s.storeError(w, err)
		return
	}
	data(w, struct {
		AppliedOpIDs []string `json:"appliedOpIds"`
		State        stateDTO `json:"state"`
	}{AppliedOpIDs: applied, State: stateDTO{State: state, CSRFToken: user.csrf}})
}

func (s *Server) storeError(w http.ResponseWriter, err error) {
	fields := make(map[string]string)
	var operation store.OperationError
	if errors.As(err, &operation) {
		fields["operation"] = operation.ID
	}
	switch {
	case errors.Is(err, store.ErrForbidden):
		forbidden(w)
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", "Запись не найдена.", fields)
	case errors.Is(err, store.ErrReference):
		fail(w, http.StatusUnprocessableEntity, "validation_failed", "Запись ссылается на недоступные или недопустимые данные.", fields)
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "conflict", "Изменение конфликтует с данными на сервере.", fields)
	default:
		s.internal(w, err)
	}
}
