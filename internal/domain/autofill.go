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
				if set.Completed {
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
	var warmup *Set
	working := make([]Set, 0, len(previous))
	for _, set := range previous {
		if !set.Completed {
			continue
		}
		if set.IsWarmup {
			warmup = &set
		} else {
			working = append(working, set)
		}
	}
	sets := make([]Set, item.WorkingSetsCount+1)
	for index := range sets {
		set := Set{IsWarmup: index == 0, Reps: item.TargetReps}
		switch {
		case index == 0 && warmup != nil:
			set.WeightKg, set.Reps = warmup.WeightKg, warmup.Reps
		case index > 0 && len(working) > 0:
			prior := working[min(index-1, len(working)-1)]
			set.WeightKg, set.Reps = prior.WeightKg, prior.Reps
		}
		sets[index] = set
	}
	return sets
}
