package domain

// PreviousSets finds the latest completed exercise across all training days.
func PreviousSets(workouts []Workout, exerciseID string) []Set {
	for _, workout := range workouts {
		if workout.Status != Completed {
			continue
		}
		for _, exercise := range workout.Exercises {
			if exercise.ExerciseID != exerciseID {
				continue
			}
			sets := make([]Set, 0, len(exercise.Sets))
			for _, set := range exercise.Sets {
				if set.Completed && !set.IsWarmup {
					sets = append(sets, set)
				}
			}
			if len(sets) > 0 {
				return sets
			}
		}
	}
	return nil
}

func Autofill(item TemplateItem, previous []Set) []Set {
	working := make([]Set, 0, len(previous))
	for _, set := range previous {
		if set.Completed && !set.IsWarmup {
			working = append(working, set)
		}
	}
	sets := make([]Set, item.WorkingSetsCount)
	for index := range sets {
		set := Set{Reps: item.TargetReps}
		if len(working) > 0 {
			set.WeightKg = working[len(working)-1].WeightKg
			set.Reps = working[min(index, len(working)-1)].Reps
		}
		sets[index] = set
	}
	return sets
}
