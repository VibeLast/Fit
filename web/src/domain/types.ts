export interface Exercise {
  id: string
  name: string
  isArchived: boolean
}

export interface TemplateItem {
  exerciseId: string
  workingSetsCount: number
  targetReps: number
}

export interface Template {
  id: string
  name: string
  position: number
  items: TemplateItem[]
}

export interface WorkoutSet {
  isWarmup: boolean
  weightKg: number
  reps: number
  completed: boolean
  completedAt: string | null
}

export interface WorkoutExercise {
  exerciseId: string
  sets: WorkoutSet[]
}

export interface Draft {
  id: string
  templateId: string | null
  titleSnapshot: string
  workoutDate: string
  startedAt: string
  exercises: WorkoutExercise[]
}

export interface Completion extends Draft {
  finishedAt: string
  updateTemplate: boolean
}

export interface Workout extends Draft {
  status: 'active' | 'completed'
  finishedAt: string | null
}

export interface WorkoutEdit {
  id: string
  workoutDate: string
  exercises: WorkoutExercise[]
}

export interface BodyWeight {
  id: string
  measuredDate: string
  weightKg: number
}

export interface Settings {
  restSeconds: number
  timeZone: string
}

export interface WeightPR {
  weightKg: number
  reps: number
}

export interface RecordPR {
  exerciseId: string
  bestWeightPR: WeightPR | null
  best1RMPR: number | null
}

export interface DayTotal {
  date: string
  workouts: number
  tonnageKg: number
}

export interface Summary {
  workoutsThisWeek: number
  workoutsLast30Days: number
  tonnageLast30Days: number
  streakWeeks: number
  records: RecordPR[]
  recordWorkoutIds: string[]
  earlierDays: DayTotal[]
  earlierRecords: RecordPR[]
  earlierRecordWorkoutIds: string[]
  earlierExerciseSets: WorkoutExercise[]
}

export interface State {
  settings: Settings
  exercises: Exercise[]
  templates: Template[]
  activeWorkout: Workout | null
  workouts: Workout[]
  bodyWeights: BodyWeight[]
  summary: Summary
  today: string
}

export interface Session {
  userId: string
  isAdmin: boolean
  authMode: 'tma' | 'pwa'
  csrfToken: string | null
}

export interface HistoryPage {
  workouts: Workout[]
  more: boolean
}

type Payloads = {
  exercise_upsert: Exercise
  exercise_delete: { id: string }
  template_upsert: Template
  template_delete: { id: string }
  workout_save_active: Draft
  workout_complete: Completion
  workout_update_completed: WorkoutEdit
  workout_delete: { id: string }
  body_weight_upsert: BodyWeight
  body_weight_delete: { id: string }
  settings_update: Pick<Settings, 'restSeconds'> & Partial<Pick<Settings, 'timeZone'>>
}

export type Change = {
  [K in keyof Payloads]: { type: K; payload: Payloads[K] }
}[keyof Payloads]
export type Operation = Change & { opId: string }

export interface OutboxItem {
  seq: number
  operation: Operation
  createdAt: string
}

export interface RestTimer {
  endsAtMs: number
  durationMs: number
}
