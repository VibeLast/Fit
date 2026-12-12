import type {
  BodyWeight, DayTotal, Exercise, HistoryPage, RecordPR, Session, Settings, State, Summary, Template,
  TemplateItem, WeightPR, Workout, WorkoutExercise, WorkoutSet,
} from '../domain/types'

export function object(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function array<T>(value: unknown, guard: (item: unknown) => item is T): value is T[] {
  return Array.isArray(value) && value.every(guard)
}

const uuid = (value: unknown): value is string => typeof value === 'string' &&
  /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(value)
export const isUserId = (value: unknown): value is string => typeof value === 'string' && /^[1-9]\d{0,18}$/.test(value)
const token = (value: unknown) => value === null ||
  (typeof value === 'string' && /^[A-Za-z0-9_-]{43}$/.test(value))
const number = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value)
const integer = (value: unknown): value is number => number(value) && Number.isSafeInteger(value)
const date = (value: unknown) => typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value) &&
  Number.isFinite(Date.parse(value))
const timestamp = (value: unknown) => typeof value === 'string' && Number.isFinite(Date.parse(value))

const set = (value: unknown): value is WorkoutSet => object(value) &&
  typeof value.isWarmup === 'boolean' && number(value.weightKg) && integer(value.reps) &&
  typeof value.completed === 'boolean' && (value.completedAt === null || timestamp(value.completedAt))
const workoutExercise = (value: unknown): value is WorkoutExercise => object(value) &&
  uuid(value.exerciseId) && array(value.sets, set)
const workout = (value: unknown): value is Workout => object(value) && uuid(value.id) &&
  (value.templateId === null || uuid(value.templateId)) && typeof value.titleSnapshot === 'string' &&
  date(value.workoutDate) && timestamp(value.startedAt) && array(value.exercises, workoutExercise) &&
  ((value.status === 'active' && value.finishedAt === null) ||
    (value.status === 'completed' && timestamp(value.finishedAt)))
const exercise = (value: unknown): value is Exercise => object(value) && uuid(value.id) &&
  typeof value.name === 'string' && typeof value.isArchived === 'boolean'
const templateItem = (value: unknown): value is TemplateItem => object(value) && uuid(value.exerciseId) &&
  integer(value.workingSetsCount) && integer(value.targetReps)
const template = (value: unknown): value is Template => object(value) && uuid(value.id) &&
  typeof value.name === 'string' && integer(value.position) && array(value.items, templateItem)
const bodyWeight = (value: unknown): value is BodyWeight => object(value) && uuid(value.id) &&
  date(value.measuredDate) && number(value.weightKg)
const settings = (value: unknown): value is Settings => object(value) && integer(value.restSeconds) &&
  typeof value.timeZone === 'string'
const weightPR = (value: unknown): value is WeightPR => object(value) && number(value.weightKg) && integer(value.reps)
const record = (value: unknown): value is RecordPR => object(value) && uuid(value.exerciseId) &&
  (value.bestWeightPR === null || weightPR(value.bestWeightPR)) &&
  (value.best1RMPR === null || number(value.best1RMPR))
const dayTotal = (value: unknown): value is DayTotal => object(value) && date(value.date) &&
  integer(value.workouts) && number(value.tonnageKg)
const summary = (value: unknown): value is Summary => object(value) && integer(value.workoutsThisWeek) &&
  integer(value.workoutsLast30Days) && number(value.tonnageLast30Days) && integer(value.streakWeeks) &&
  array(value.records, record) && array(value.recordWorkoutIds, uuid) && array(value.earlierDays, dayTotal) &&
  array(value.earlierRecords, record) && array(value.earlierRecordWorkoutIds, uuid) && array(value.earlierExerciseSets, workoutExercise)

export const isState = (value: unknown): value is State => object(value) && settings(value.settings) &&
  array(value.exercises, exercise) && array(value.templates, template) &&
  (value.activeWorkout === null || (workout(value.activeWorkout) && value.activeWorkout.status === 'active')) &&
  array(value.workouts, workout) && value.workouts.every(item => item.status === 'completed') &&
  array(value.bodyWeights, bodyWeight) && summary(value.summary) && date(value.today)

export type StateResponse = State & { csrfToken: string | null }

export const isStateResponse = (value: unknown): value is StateResponse =>
  object(value) && token(value.csrfToken) && isState(value)
export const isSession = (value: unknown): value is Session => object(value) && isUserId(value.userId) &&
  typeof value.isAdmin === 'boolean' && (value.authMode === 'tma' || value.authMode === 'pwa') && token(value.csrfToken)

export function isSync(value: unknown): value is { appliedOpIds: string[]; state: StateResponse } {
  return object(value) && array(value.appliedOpIds, uuid) && isStateResponse(value.state)
}

export function isHistory(value: unknown): value is HistoryPage {
  return object(value) && array(value.workouts, workout) &&
    value.workouts.every(item => item.status === 'completed') && typeof value.more === 'boolean'
}

export function isLogout(value: unknown): value is { ok: true } {
  return object(value) && value.ok === true
}
