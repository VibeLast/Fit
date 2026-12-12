package domain

import (
	"maps"
	"slices"
	"strings"
	"time"
)

const DateLayout = "2006-01-02"

type Metrics struct {
	TonnageKg          float64
	MaxWorkingWeightKg *float64
	Estimated1RMKg     *float64
}

type WeightPR struct {
	WeightKg float64 `json:"weightKg"`
	Reps     int     `json:"reps"`
}

type Record struct {
	ExerciseID   string    `json:"exerciseId"`
	BestWeightPR *WeightPR `json:"bestWeightPR"`
	Best1RMPR    *float64  `json:"best1RMPR"`
}

type DayTotal struct {
	Date      string  `json:"date"`
	Workouts  int     `json:"workouts"`
	TonnageKg float64 `json:"tonnageKg"`
}

type Summary struct {
	WorkoutsThisWeek    int               `json:"workoutsThisWeek"`
	WorkoutsLast30Days  int               `json:"workoutsLast30Days"`
	TonnageLast30Days   float64           `json:"tonnageLast30Days"`
	StreakWeeks         int               `json:"streakWeeks"`
	Records             []Record          `json:"records"`
	RecordWorkoutIDs    []string          `json:"recordWorkoutIds"`
	EarlierDays         []DayTotal        `json:"earlierDays"`
	EarlierRecords      []Record          `json:"earlierRecords"`
	EarlierRecordIDs    []string          `json:"earlierRecordWorkoutIds"`
	EarlierExerciseSets []WorkoutExercise `json:"earlierExerciseSets"`
}

func Estimated1RM(weight float64, reps int) float64 {
	if reps <= 1 {
		return weight
	}
	return weight * (1 + float64(reps)/30)
}

func ExerciseMetrics(sets []Set) Metrics {
	var metrics Metrics
	for _, set := range sets {
		if !set.Completed || set.IsWarmup {
			continue
		}
		metrics.TonnageKg += set.WeightKg * float64(set.Reps)
		metrics.MaxWorkingWeightKg = maximum(metrics.MaxWorkingWeightKg, set.WeightKg)
		metrics.Estimated1RMKg = maximum(metrics.Estimated1RMKg, Estimated1RM(set.WeightKg, set.Reps))
	}
	return metrics
}

func maximum(current *float64, value float64) *float64 {
	if current == nil || value > *current {
		return &value
	}
	return current
}

func WorkoutTonnage(workout Workout) float64 {
	total := 0.0
	for _, exercise := range workout.Exercises {
		total += ExerciseMetrics(exercise.Sets).TonnageKg
	}
	return total
}

// Summarize receives completed workouts sorted newest first.
func Summarize(workouts []Workout, visibleCount int, today time.Time) Summary {
	result := Summary{
		RecordWorkoutIDs:    make([]string, 0),
		EarlierDays:         make([]DayTotal, 0),
		EarlierRecordIDs:    make([]string, 0),
		EarlierExerciseSets: make([]WorkoutExercise, 0),
	}
	records := make(map[string]Record)
	earlier := make(map[string]DayTotal)
	earlierSets := make(map[string]WorkoutExercise)
	days := make(map[string]DayTotal)
	result.EarlierRecords = make([]Record, 0)
	for index := len(workouts) - 1; index >= 0; index-- {
		workout := workouts[index]
		recordSet := false
		if index == visibleCount-1 {
			result.EarlierRecords = sortedRecords(records)
		}
		for _, exercise := range workout.Exercises {
			updated, improved := updateRecord(records[exercise.ExerciseID], exercise)
			if updated.BestWeightPR != nil {
				records[exercise.ExerciseID] = updated
			}
			recordSet = recordSet || improved
			if index >= visibleCount && len(exercise.Sets) > 0 {
				earlierSets[exercise.ExerciseID] = exercise
			}
		}
		total := WorkoutTonnage(workout)
		accumulateDay(days, workout.WorkoutDate, total)
		if index >= visibleCount {
			accumulateDay(earlier, workout.WorkoutDate, total)
			if recordSet {
				result.EarlierRecordIDs = append(result.EarlierRecordIDs, workout.ID)
			}
		} else if recordSet {
			result.RecordWorkoutIDs = append(result.RecordWorkoutIDs, workout.ID)
		}
	}
	result.Records = sortedRecords(records)
	for _, day := range earlier {
		result.EarlierDays = append(result.EarlierDays, day)
	}
	slices.SortFunc(result.EarlierDays, func(a, b DayTotal) int { return strings.Compare(a.Date, b.Date) })
	for _, exercise := range earlierSets {
		result.EarlierExerciseSets = append(result.EarlierExerciseSets, exercise)
	}
	slices.SortFunc(result.EarlierExerciseSets, func(a, b WorkoutExercise) int {
		return strings.Compare(a.ExerciseID, b.ExerciseID)
	})
	fillActivity(&result, days, today)
	return result
}

func updateRecord(record Record, exercise WorkoutExercise) (Record, bool) {
	record.ExerciseID = exercise.ExerciseID
	improved := false
	for _, set := range exercise.Sets {
		if !set.Completed || set.IsWarmup || set.WeightKg <= 0 {
			continue
		}
		weight := record.BestWeightPR
		if weight == nil || set.WeightKg > weight.WeightKg {
			improved = true
		}
		if weight == nil || set.WeightKg > weight.WeightKg || (set.WeightKg == weight.WeightKg && set.Reps > weight.Reps) {
			record.BestWeightPR = &WeightPR{WeightKg: set.WeightKg, Reps: set.Reps}
		}
		oneRep := Estimated1RM(set.WeightKg, set.Reps)
		if record.Best1RMPR == nil || oneRep > *record.Best1RMPR {
			record.Best1RMPR = &oneRep
			improved = true
		}
	}
	return record, improved
}

func sortedRecords(records map[string]Record) []Record {
	result := make([]Record, 0, len(records))
	for _, record := range records {
		result = append(result, record)
	}
	slices.SortFunc(result, func(a, b Record) int { return strings.Compare(a.ExerciseID, b.ExerciseID) })
	return result
}

func accumulateDay(days map[string]DayTotal, date string, total float64) {
	day := days[date]
	day.Date = date
	day.Workouts++
	day.TonnageKg += total
	days[date] = day
}

func monday(date time.Time) time.Time {
	return date.AddDate(0, 0, -(int(date.Weekday())+6)%7)
}

func fillActivity(summary *Summary, days map[string]DayTotal, today time.Time) {
	lastDay := today.Format(DateLayout)
	firstDay := today.AddDate(0, 0, -29).Format(DateLayout)
	week := monday(today)
	weekStart := week.Format(DateLayout)
	weeks := make(map[string]bool)
	for _, date := range slices.Sorted(maps.Keys(days)) {
		total := days[date]
		if date > lastDay {
			continue
		}
		if date >= weekStart {
			summary.WorkoutsThisWeek += total.Workouts
		}
		if date >= firstDay {
			summary.WorkoutsLast30Days += total.Workouts
			summary.TonnageLast30Days += total.TonnageKg
		}
		day, err := time.Parse(DateLayout, date)
		if err == nil {
			weeks[monday(day).Format(DateLayout)] = true
		}
	}
	if !weeks[weekStart] {
		week = week.AddDate(0, 0, -7)
	}
	for weeks[week.Format(DateLayout)] {
		summary.StreakWeeks++
		week = week.AddDate(0, 0, -7)
	}
}
