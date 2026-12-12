package domain

import "time"

const (
	Active    = "active"
	Completed = "completed"
)

type Exercise struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsArchived bool   `json:"isArchived"`
}

type TemplateItem struct {
	ExerciseID       string `json:"exerciseId"`
	WorkingSetsCount int    `json:"workingSetsCount"`
	TargetReps       int    `json:"targetReps"`
}

type Template struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Position int            `json:"position"`
	Items    []TemplateItem `json:"items"`
}

type Set struct {
	IsWarmup    bool       `json:"isWarmup"`
	WeightKg    float64    `json:"weightKg"`
	Reps        int        `json:"reps"`
	Completed   bool       `json:"completed"`
	CompletedAt *time.Time `json:"completedAt"`
}

type WorkoutExercise struct {
	ExerciseID string `json:"exerciseId"`
	Sets       []Set  `json:"sets"`
}

type Draft struct {
	ID            string            `json:"id"`
	TemplateID    *string           `json:"templateId"`
	TitleSnapshot string            `json:"titleSnapshot"`
	WorkoutDate   string            `json:"workoutDate"`
	StartedAt     time.Time         `json:"startedAt"`
	Exercises     []WorkoutExercise `json:"exercises"`
}

type Completion struct {
	Draft
	FinishedAt     time.Time `json:"finishedAt"`
	UpdateTemplate bool      `json:"updateTemplate"`
}

type WorkoutEdit struct {
	ID          string            `json:"id"`
	WorkoutDate string            `json:"workoutDate"`
	Exercises   []WorkoutExercise `json:"exercises"`
}

type Workout struct {
	Draft
	Status     string     `json:"status"`
	FinishedAt *time.Time `json:"finishedAt"`
}

type BodyWeight struct {
	ID           string  `json:"id"`
	MeasuredDate string  `json:"measuredDate"`
	WeightKg     float64 `json:"weightKg"`
}

type Settings struct {
	RestSeconds int    `json:"restSeconds"`
	TimeZone    string `json:"timeZone"`
}

type State struct {
	Settings      Settings     `json:"settings"`
	Exercises     []Exercise   `json:"exercises"`
	Templates     []Template   `json:"templates"`
	ActiveWorkout *Workout     `json:"activeWorkout"`
	Workouts      []Workout    `json:"workouts"`
	BodyWeights   []BodyWeight `json:"bodyWeights"`
	Summary       Summary      `json:"summary"`
	Today         string       `json:"today"`
}

// NormalizeWorkout converts stored sets to the shared-weight format used by the app.
func NormalizeWorkout(workout *Workout) {
	for i := range workout.Exercises {
		exercise := &workout.Exercises[i]
		sets := exercise.Sets[:0]
		var weight float64
		for _, set := range exercise.Sets {
			if set.IsWarmup {
				continue
			}
			if len(sets) == 0 || set.Completed {
				weight = set.WeightKg
			}
			sets = append(sets, set)
		}
		if len(sets) == 0 && workout.Status == Active {
			sets = append(sets, Set{Reps: 10})
		}
		for position := range sets {
			sets[position].WeightKg = weight
		}
		exercise.Sets = sets
	}
}

// CompletedExercises keeps the sets recorded in the history while preserving their order.
func CompletedExercises(exercises []WorkoutExercise) []WorkoutExercise {
	result := make([]WorkoutExercise, 0, len(exercises))
	for _, exercise := range exercises {
		sets := make([]Set, 0, len(exercise.Sets))
		for _, set := range exercise.Sets {
			if set.Completed {
				sets = append(sets, set)
			}
		}
		if len(sets) > 0 {
			result = append(result, WorkoutExercise{ExerciseID: exercise.ExerciseID, Sets: sets})
		}
	}
	return result
}

func TemplateItems(exercises []WorkoutExercise, previous []TemplateItem) []TemplateItem {
	targets := make(map[string]int, len(previous))
	for _, item := range previous {
		targets[item.ExerciseID] = item.TargetReps
	}
	items := make([]TemplateItem, 0, len(exercises))
	for _, exercise := range exercises {
		count := 0
		for _, set := range exercise.Sets {
			if !set.IsWarmup {
				count++
			}
		}
		target := targets[exercise.ExerciseID]
		if target == 0 {
			target = 10
		}
		items = append(items, TemplateItem{exercise.ExerciseID, max(1, count), target})
	}
	return items
}
