package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"workout-assistant/internal/domain"
	"workout-assistant/internal/store"
)

var (
	uuidV4  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	pwaCode = regexp.MustCompile(`^[0-9]{6}$`)
)

type operationDTO struct {
	OpID    string          `json:"opId"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

func decode(reader io.Reader, target any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errors.New("multiple JSON values")
	}
	return nil
}

func parseMutation(op operationDTO) (store.Mutation, string) {
	if !uuidV4.MatchString(op.OpID) {
		return store.Mutation{}, "opId"
	}
	raw := bytes.TrimSpace(op.Payload)
	if len(raw) == 0 || raw[0] != '{' {
		return store.Mutation{}, "payload"
	}
	var payload any
	var field string
	switch op.Type {
	case "exercise_upsert":
		payload, field = parsePayload(raw, func(value *domain.Exercise) string {
			value.Name = strings.TrimSpace(value.Name)
			if !uuidV4.MatchString(value.ID) {
				return "id"
			}
			if !validName(value.Name) {
				return "name"
			}
			return ""
		})
	case "template_upsert":
		payload, field = parsePayload(raw, validateTemplate)
	case "workout_save_active":
		payload, field = parsePayload(raw, func(value *domain.Draft) string { return validateDraft(value, true) })
	case "workout_complete":
		payload, field = parsePayload(raw, validateCompletion)
	case "workout_update_completed":
		payload, field = parsePayload(raw, func(value *domain.WorkoutEdit) string {
			if !uuidV4.MatchString(value.ID) {
				return "id"
			}
			if !validDate(value.WorkoutDate) {
				return "workoutDate"
			}
			return validateSets(value.Exercises, false, true)
		})
	case "body_weight_upsert":
		payload, field = parsePayload(raw, func(value *domain.BodyWeight) string {
			if !uuidV4.MatchString(value.ID) {
				return "id"
			}
			if !validDate(value.MeasuredDate) {
				return "measuredDate"
			}
			if !within(value.WeightKg, 20, 400) {
				return "weightKg"
			}
			return ""
		})
	case "settings_update":
		payload, field = parsePayload(raw, func(value *domain.Settings) string {
			if value.RestSeconds < 15 || value.RestSeconds > 600 {
				return "restSeconds"
			}
			if value.TimeZone != "" {
				if _, err := time.LoadLocation(value.TimeZone); err != nil || len(value.TimeZone) > 100 || value.TimeZone == "Local" {
					return "timeZone"
				}
			}
			return ""
		})
	case "exercise_delete", "template_delete", "workout_delete", "body_weight_delete":
		var value struct {
			ID string `json:"id"`
		}
		if err := decode(bytes.NewReader(raw), &value); err != nil {
			return store.Mutation{}, "payload"
		}
		if !uuidV4.MatchString(value.ID) {
			return store.Mutation{}, "id"
		}
		switch op.Type {
		case "exercise_delete":
			payload = store.DeleteExercise(value.ID)
		case "template_delete":
			payload = store.DeleteTemplate(value.ID)
		case "workout_delete":
			payload = store.DeleteWorkout(value.ID)
		case "body_weight_delete":
			payload = store.DeleteBodyWeight(value.ID)
		}
	default:
		field = "type"
	}
	return store.Mutation{ID: op.OpID, Type: op.Type, Payload: payload}, field
}

func parsePayload[T any](raw []byte, validate func(*T) string) (T, string) {
	var value T
	if err := decode(bytes.NewReader(raw), &value); err != nil {
		return value, "payload"
	}
	field := validate(&value)
	return value, field
}

func validName(value string) bool { return value != "" && utf8.RuneCountInString(value) <= 100 }

func validDate(value string) bool {
	date, err := time.Parse(domain.DateLayout, value)
	return err == nil && date.Year() >= 1 && date.Format(domain.DateLayout) == value
}

func within(value, minimum, maximum float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= minimum && value <= maximum
}

func validateTemplate(value *domain.Template) string {
	value.Name = strings.TrimSpace(value.Name)
	if !uuidV4.MatchString(value.ID) {
		return "id"
	}
	if !validName(value.Name) {
		return "name"
	}
	if value.Position < 0 || int64(value.Position) > 1<<53-1 {
		return "position"
	}
	if len(value.Items) < 1 || len(value.Items) > 40 {
		return "items"
	}
	exercises := make(map[string]bool, len(value.Items))
	for _, item := range value.Items {
		if !uuidV4.MatchString(item.ExerciseID) || exercises[item.ExerciseID] {
			return "exerciseId"
		}
		exercises[item.ExerciseID] = true
		if item.WorkingSetsCount < 1 || item.WorkingSetsCount > 20 {
			return "workingSetsCount"
		}
		if item.TargetReps < 1 || item.TargetReps > 200 {
			return "targetReps"
		}
	}
	return ""
}

func validateDraft(value *domain.Draft, active bool) string {
	value.TitleSnapshot = strings.TrimSpace(value.TitleSnapshot)
	switch {
	case !uuidV4.MatchString(value.ID):
		return "id"
	case value.TemplateID != nil && !uuidV4.MatchString(*value.TemplateID):
		return "templateId"
	case !validName(value.TitleSnapshot):
		return "titleSnapshot"
	case !validDate(value.WorkoutDate):
		return "workoutDate"
	case value.StartedAt.IsZero():
		return "startedAt"
	}
	return validateSets(value.Exercises, active, !active)
}

func validateCompletion(value *domain.Completion) string {
	if field := validateDraft(&value.Draft, false); field != "" {
		return field
	}
	if value.FinishedAt.IsZero() || value.FinishedAt.Before(value.StartedAt) {
		return "finishedAt"
	}
	if value.UpdateTemplate {
		if value.TemplateID == nil {
			return "templateId"
		}
		for _, item := range domain.TemplateItems(value.Exercises, nil) {
			if item.WorkingSetsCount > 20 {
				return "workingSetsCount"
			}
		}
	}
	return ""
}

func validateSets(exercises []domain.WorkoutExercise, requireWarmup, requireCompleted bool) string {
	if len(exercises) < 1 || len(exercises) > 40 {
		return "exercises"
	}
	seen := make(map[string]bool, len(exercises))
	completed := 0
	for _, exercise := range exercises {
		if !uuidV4.MatchString(exercise.ExerciseID) || seen[exercise.ExerciseID] {
			return "exerciseId"
		}
		seen[exercise.ExerciseID] = true
		if len(exercise.Sets) < 1 || len(exercise.Sets) > 30 {
			return "sets"
		}
		for index, set := range exercise.Sets {
			if (index != 0 && set.IsWarmup) || (requireWarmup && index == 0 && !set.IsWarmup) {
				return "isWarmup"
			}
			if !within(set.WeightKg, 0, 2000) {
				return "weightKg"
			}
			if set.Reps < 0 || set.Reps > 1000 || (set.Completed && set.Reps == 0) {
				return "reps"
			}
			if !set.Completed && set.CompletedAt != nil {
				return "completedAt"
			}
			if set.Completed {
				completed++
			}
		}
	}
	if requireCompleted && completed == 0 {
		return "completed"
	}
	return ""
}
