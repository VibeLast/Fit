import type {
  Change, Draft, Exercise, RecordPR, State, Summary, TemplateItem, Workout, WorkoutExercise, WorkoutSet,
} from './types'

const utcDate = (date: string) => new Date(date + 'T12:00:00Z')
const kilos = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 1 })
export const kg = (weight: number) => kilos.format(weight)
export const labelDate = (date: string) => new Intl.DateTimeFormat('ru-RU', {
  day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC',
}).format(utcDate(date))

export function parseUTCOffset(value: string) {
  const text = value.trim().replace('−', '-')
  const hours = Number(text)
  return /^[+-]?\d{1,2}$/.test(text) && hours >= -12 && hours <= 14 ? hours : null
}

function fixedUTCOffset(timeZone: string) {
  if (timeZone === 'UTC') return 0
  return /^UTC[+-]/.test(timeZone) ? parseUTCOffset(timeZone.slice(3)) : null
}

export function utcOffsetInput(timeZone: string) {
  const offset = fixedUTCOffset(timeZone)
  if (offset !== null) return offset > 0 ? '+' + offset : String(offset)
  try {
    const parts = new Intl.DateTimeFormat('en', { timeZone, timeZoneName: 'shortOffset' }).formatToParts(new Date())
    return parts.find(part => part.type === 'timeZoneName')?.value.replace(/^GMT/, '') || '0'
  } catch {
    return ''
  }
}

export function todayIn(timeZone: string) {
  const offset = fixedUTCOffset(timeZone)
  if (offset !== null) return new Date(Date.now() + offset * 3_600_000).toISOString().slice(0, 10)
  const parts = new Intl.DateTimeFormat('en', {
    timeZone, year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(new Date())
  const part = (kind: string) => parts.find(({ type }) => kind === type)?.value
  return `${part('year')}-${part('month')}-${part('day')}`
}

function shiftDate(date: string, days: number) {
  const shifted = utcDate(date)
  shifted.setUTCDate(shifted.getUTCDate() + days)
  return shifted.toISOString().slice(0, 10)
}

function monday(date: string) {
  return shiftDate(date, -(utcDate(date).getUTCDay() + 6) % 7)
}

function estimate({ weightKg, reps }: WorkoutSet) {
  return reps <= 1 ? weightKg : weightKg * (1 + reps / 30)
}

export function exerciseMetrics(sets: WorkoutSet[]) {
  let tonnageKg = 0
  let maxWorkingWeightKg: number | null = null
  let estimated1RMKg: number | null = null
  for (const set of sets) {
    if (!set.completed || set.isWarmup) continue
    tonnageKg += set.weightKg * set.reps
    maxWorkingWeightKg = Math.max(maxWorkingWeightKg ?? 0, set.weightKg)
    estimated1RMKg = Math.max(estimated1RMKg ?? 0, estimate(set))
  }
  return { tonnageKg, maxWorkingWeightKg, estimated1RMKg }
}

export function tonnage(workout: Workout) {
  return workout.exercises.reduce((total, exercise) => total + exerciseMetrics(exercise.sets).tonnageKg, 0)
}

export function completedExercises(exercises: WorkoutExercise[]) {
  return exercises
    .map(exercise => ({ ...exercise, sets: exercise.sets.filter(set => set.completed) }))
    .filter(exercise => exercise.sets.length > 0)
}

export function summarize(workouts: Workout[], baseline: Summary, today: string): Summary {
  const days = new Map(baseline.earlierDays.map(day => [day.date, { ...day }]))
  const records = new Map(baseline.earlierRecords.map(record => [record.exerciseId, { ...record }]))
  const recordWorkoutIds = [...baseline.earlierRecordWorkoutIds]
  for (const workout of [...workouts].reverse()) {
    let improved = false
    for (const exercise of workout.exercises) {
      const current: RecordPR = records.get(exercise.exerciseId) ?? {
        exerciseId: exercise.exerciseId, bestWeightPR: null, best1RMPR: null,
      }
      for (const set of exercise.sets) {
        if (set.isWarmup || !set.completed || set.weightKg <= 0) continue
        const bestWeight = current.bestWeightPR
        if (!bestWeight || set.weightKg > bestWeight.weightKg) improved = true
        if (!bestWeight || set.weightKg > bestWeight.weightKg ||
            (set.weightKg === bestWeight.weightKg && set.reps > bestWeight.reps)) {
          current.bestWeightPR = { weightKg: set.weightKg, reps: set.reps }
        }
        const oneRep = estimate(set)
        if (current.best1RMPR === null || oneRep > current.best1RMPR) {
          current.best1RMPR = oneRep
          improved = true
        }
      }
      if (current.bestWeightPR) records.set(exercise.exerciseId, current)
    }
    if (improved) recordWorkoutIds.push(workout.id)
    const date = workout.workoutDate
    const day = days.get(date) ?? { date, workouts: 0, tonnageKg: 0 }
    day.workouts++
    day.tonnageKg += tonnage(workout)
    days.set(date, day)
  }
  const summary: Summary = {
    ...baseline, workoutsThisWeek: 0, workoutsLast30Days: 0, tonnageLast30Days: 0, streakWeeks: 0,
    records: [...records.values()], recordWorkoutIds,
  }
  const weekStart = monday(today)
  const monthStart = shiftDate(today, -29)
  const weeks = new Set<string>()
  for (const [date, day] of days) {
    if (date > today) continue
    if (date >= weekStart) summary.workoutsThisWeek += day.workouts
    if (date >= monthStart) {
      summary.workoutsLast30Days += day.workouts
      summary.tonnageLast30Days += day.tonnageKg
    }
    weeks.add(monday(date))
  }
  let week = weeks.has(weekStart) ? weekStart : shiftDate(weekStart, -7)
  while (weeks.has(week)) {
    summary.streakWeeks++
    week = shiftDate(week, -7)
  }
  return summary
}

export function lastSets(state: State, exerciseId: string) {
  for (const workout of state.workouts) {
    const sets = workout.exercises.find(exercise => exercise.exerciseId === exerciseId)?.sets
      .filter(set => set.completed && !set.isWarmup)
    if (sets?.length) return sets
  }
  return state.summary.earlierExerciseSets.find(exercise => exercise.exerciseId === exerciseId)?.sets
    .filter(set => set.completed && !set.isWarmup) ?? []
}

export function normalizeWorkout(workout: Workout): Workout {
  const exercises = workout.exercises.map(exercise => {
    const firstWeight = exercise.sets[0]?.weightKg
    if ((exercise.sets.length || workout.status === 'completed') &&
        exercise.sets.every(set => !set.isWarmup && set.weightKg === firstWeight)) return exercise

    const working = exercise.sets.filter(set => !set.isWarmup)
    if (working.length === 0 && workout.status === 'active') {
      return { ...exercise, sets: [newSet(0, 10, [], 0)] }
    }
    const weightKg = working.filter(set => set.completed).at(-1)?.weightKg ?? working[0]?.weightKg ?? 0
    return { ...exercise, sets: working.map(set => ({ ...set, weightKg })) }
  })
  return { ...workout, exercises }
}

export function priorSet(sets: WorkoutSet[], index: number) {
  return sets.at(Math.min(index, sets.length - 1))
}

export function newSet(index: number, targetReps: number, previous: WorkoutSet[], weightKg: number): WorkoutSet {
  return {
    isWarmup: false, weightKg, reps: priorSet(previous, index)?.reps ?? targetReps,
    completed: false, completedAt: null,
  }
}

export function newWorkoutExercise(state: State, item: TemplateItem): WorkoutExercise {
  const previous = lastSets(state, item.exerciseId)
  const weightKg = previous.at(-1)?.weightKg ?? 0
  return {
    exerciseId: item.exerciseId,
    sets: Array.from({ length: item.workingSetsCount }, (_, index) => newSet(index, item.targetReps, previous, weightKg)),
  }
}

export function templateItems(exercises: WorkoutExercise[], previous: TemplateItem[]): TemplateItem[] {
  return exercises.map(({ exerciseId, sets }) => ({
    exerciseId,
    workingSetsCount: Math.max(1, sets.filter(set => !set.isWarmup).length),
    targetReps: previous.find(item => item.exerciseId === exerciseId)?.targetReps ?? 10,
  }))
}

export function draftOf(workout: Workout): Draft {
  const { id, templateId, titleSnapshot, workoutDate, startedAt, exercises } = workout
  return { id, templateId, titleSnapshot, workoutDate, startedAt, exercises }
}

export function exerciseName(catalog: Exercise[], id: string) {
  return catalog.find(exercise => exercise.id === id)?.name ?? 'Упражнение'
}

function upsert<T extends { id: string }>(items: T[], item: T) {
  const index = items.findIndex(old => old.id === item.id)
  return index < 0 ? [...items, item] : items.map(old => old.id === item.id ? item : old)
}

export function workoutOrder(a: Workout, b: Workout) {
  return b.workoutDate.localeCompare(a.workoutDate) ||
    (Date.parse(b.startedAt) - Date.parse(a.startedAt)) || b.id.localeCompare(a.id)
}

export function applyChange(state: State, change: Change): State {
  switch (change.type) {
    case 'exercise_upsert':
      return { ...state, exercises: upsert(state.exercises, change.payload).sort((a, b) =>
        Number(a.isArchived) - Number(b.isArchived) || a.name.localeCompare(b.name, 'ru')) }
    case 'exercise_delete': {
      const id = change.payload.id
      const isUsed = state.templates.some(template => template.items.some(item => item.exerciseId === id)) ||
        [...state.workouts, state.activeWorkout].some(workout => workout?.exercises.some(item => item.exerciseId === id)) ||
        state.summary.earlierExerciseSets.some(item => item.exerciseId === id)
      return { ...state, exercises: isUsed
        ? state.exercises.map(exercise => exercise.id === id ? { ...exercise, isArchived: true } : exercise)
        : state.exercises.filter(exercise => exercise.id !== id) }
    }
    case 'template_upsert':
      return { ...state, templates: upsert(state.templates, change.payload).sort((a, b) => a.position - b.position) }
    case 'template_delete': {
      const id = change.payload.id
      const unlink = (workout: Workout) => workout.templateId === id ? { ...workout, templateId: null } : workout
      return { ...state, templates: state.templates.filter(template => template.id !== id),
        activeWorkout: state.activeWorkout && unlink(state.activeWorkout), workouts: state.workouts.map(unlink) }
    }
    case 'workout_save_active':
      if (state.workouts.some(workout => workout.id === change.payload.id)) return state
      return { ...state, activeWorkout: normalizeWorkout({ ...change.payload, status: 'active', finishedAt: null }) }
    case 'workout_complete': {
      const { updateTemplate, ...draft } = change.payload
      const workout = normalizeWorkout({ ...draft, status: 'completed', exercises: completedExercises(draft.exercises) })
      const templates = updateTemplate
        ? state.templates.map(template => template.id === draft.templateId
          ? { ...template, items: templateItems(draft.exercises, template.items) } : template)
        : state.templates
      return { ...state, templates, workouts: upsert(state.workouts, workout).sort(workoutOrder),
        activeWorkout: state.activeWorkout?.id === workout.id ? null : state.activeWorkout }
    }
    case 'workout_update_completed':
      return { ...state, workouts: state.workouts.map(workout => workout.id === change.payload.id
        ? normalizeWorkout({ ...workout, ...change.payload, exercises: completedExercises(change.payload.exercises) })
        : workout).sort(workoutOrder) }
    case 'workout_delete':
      return { ...state, workouts: state.workouts.filter(workout => workout.id !== change.payload.id),
        activeWorkout: state.activeWorkout?.id === change.payload.id ? null : state.activeWorkout }
    case 'body_weight_upsert':
      return { ...state, bodyWeights: upsert(state.bodyWeights.filter(weight =>
        weight.measuredDate !== change.payload.measuredDate), change.payload).sort((a, b) => b.measuredDate.localeCompare(a.measuredDate)) }
    case 'body_weight_delete':
      return { ...state, bodyWeights: state.bodyWeights.filter(weight => weight.id !== change.payload.id) }
    case 'settings_update':
      return { ...state, settings: { ...state.settings, ...change.payload } }
  }
}
