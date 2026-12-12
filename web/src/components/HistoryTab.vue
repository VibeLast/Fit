<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { exerciseName, kg, labelDate, tonnage, workoutOrder } from '../domain/calc'
import type { Change, HistoryPage, State, Workout, WorkoutEdit, WorkoutExercise } from '../domain/types'
import DialogSheet from './DialogSheet.vue'

const props = defineProps<{ state: State; loadOlder: (before: string) => Promise<HistoryPage> }>()
const emit = defineEmits<{ change: [change: Change] }>()
const selected = ref('')
const edited = ref<WorkoutEdit | null>(null)
const confirming = ref(false)
const message = ref('')
const older = shallowRef<Workout[]>([])
const cursor = ref('')
const hasMore = ref(true)
const loading = ref(false)
const loadError = ref('')
const workouts = computed(() => [...new Map([...older.value, ...props.state.workouts].map(item => [item.id, item])).values()].sort(workoutOrder))
const workout = computed(() => workouts.value.find(item => item.id === selected.value))

const groups = computed(() => {
  const byDay = new Map<string, Workout[]>()
  for (const workout of workouts.value) {
    const group = byDay.get(workout.workoutDate) ?? []
    group.push(workout)
    byDay.set(workout.workoutDate, group)
  }
  return [...byDay]
})

function cursorFor(workout: Workout) {
  return [workout.workoutDate, workout.startedAt, workout.id].join(',')
}

async function loadOlder() {
  const last = props.state.workouts.at(-1)
  if (!last || loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const page = await props.loadOlder(cursor.value || cursorFor(last))
    const boundary = page.workouts.at(-1)
    if (boundary) cursor.value = cursorFor(boundary)
    older.value = [...new Map([...older.value, ...page.workouts].map(item => [item.id, item])).values()]
    hasMore.value = page.more
  } catch {
    loadError.value = 'Для загрузки ранних тренировок нужно подключение к серверу.'
  } finally {
    loading.value = false
  }
}

function duration(workout: Workout) {
  if (!workout.finishedAt) return ''
  const minutes = Math.max(0, Math.floor((Date.parse(workout.finishedAt) - Date.parse(workout.startedAt)) / 60_000))
  return minutes < 1 ? '< 1 мин' : `${minutes} мин`
}

function edit() {
  if (!workout.value) return
  const { id, workoutDate, exercises } = workout.value
  edited.value = { id, workoutDate, exercises: exercises.map(exercise =>
    ({ ...exercise, sets: exercise.sets.map(set => ({ ...set })) })) }
  message.value = ''
}

function save() {
  const value = edited.value
  if (!value) return
  const exercises = value.exercises.filter(exercise => exercise.sets.length)
  if (!exercises.length) {
    message.value = 'В записи должен остаться хотя бы один подход.'
    return
  }
  emit('change', { type: 'workout_update_completed', payload: { ...value, exercises } })
  older.value = older.value.map(item => item.id === value.id ? { ...item, ...value, exercises } : item)
  edited.value = null
}

function addSet(index: number) {
  const sets = edited.value?.exercises[index]?.sets
  if (!sets || sets.length >= 30) return
  const prior = sets.at(-1)
  sets.push({ isWarmup: false, weightKg: prior?.weightKg ?? 0, reps: prior?.reps ?? 10, completed: true, completedAt: null })
}

function editSharedWeight(exercise: WorkoutExercise, event: Event) {
  if (!(event.target instanceof HTMLInputElement)) return
  const weight = event.target.valueAsNumber
  if (Number.isFinite(weight) && weight >= 0 && weight <= 2000) {
    for (const set of exercise.sets) set.weightKg = weight
  }
}

function close() {
  selected.value = ''
  edited.value = null
  confirming.value = false
}

function remove() {
  if (!selected.value) return
  emit('change', { type: 'workout_delete', payload: { id: selected.value } })
  older.value = older.value.filter(item => item.id !== selected.value)
  close()
}
</script>

<template>
  <section class="page-section">
    <div class="page-heading"><div><p class="eyebrow">Завершённые тренировки</p><h1>История</h1></div></div>
    <div v-if="!groups.length" class="empty panel stack">
      <h2>Пока нет записей</h2>
      <p>Завершите тренировку, чтобы увидеть её подходы и тоннаж.</p>
    </div>
    <section v-for="[date, workouts] in groups" :key="date" class="history-group">
      <h2 class="group-label">{{ labelDate(date) }}</h2>
      <button v-for="item in workouts" :key="item.id" class="panel history-card" @click="selected = item.id">
        <span class="history-title">{{ item.titleSnapshot }}</span>
        <span v-if="state.summary.recordWorkoutIds.includes(item.id)" class="tag">PR</span>
        <span class="history-meta"><strong>{{ kg(tonnage(item)) }} кг</strong> · {{ duration(item) }} · Упражнений {{ item.exercises.length }}</span>
        <span class="history-arrow" aria-hidden="true">→</span>
      </button>
    </section>
    <button v-if="state.summary.earlierDays.length && hasMore" class="button wide" :disabled="loading" @click="loadOlder">
      {{ loading ? 'Загрузка…' : 'Загрузить ещё' }}
    </button>
    <p v-if="loadError" class="form-message" role="status">{{ loadError }}</p>
  </section>

  <DialogSheet :open="Boolean(workout)" :title="workout?.titleSnapshot ?? 'Тренировка'"
               :swipe-to-close="!edited && !confirming" @close="close">
    <div v-if="workout" class="stack">
      <template v-if="confirming">
        <p>Запись за {{ labelDate(workout.workoutDate) }} будет удалена из истории.</p>
        <div class="card-actions">
          <button class="button" @click="confirming = false">Отмена</button>
          <button class="button danger" @click="remove">Удалить запись</button>
        </div>
      </template>
      <form v-else-if="edited" class="stack" @submit.prevent="save">
        <label class="field"><span>Дата тренировки</span><input v-model="edited.workoutDate" type="date" required></label>
        <div v-for="(exercise, exerciseIndex) in edited.exercises" :key="exercise.exerciseId" class="edit-card stack">
          <strong>{{ exerciseName(state.exercises, exercise.exerciseId) }}</strong>
          <label v-if="exercise.sets.length" class="field exercise-weight">
            <span>Вес упражнения, кг</span>
            <input :value="exercise.sets[0].weightKg" type="number" inputmode="decimal" min="0" max="2000" step="any"
                   required @input="editSharedWeight(exercise, $event)">
          </label>
          <div v-for="(set, setIndex) in exercise.sets" :key="setIndex" class="history-set-edit">
            <span class="set-index">{{ setIndex + 1 }}</span>
            <label class="field"><span>Повторы</span><input v-model.number="set.reps" type="number" inputmode="numeric" min="1" max="1000" required></label>
            <button type="button" class="icon-button" aria-label="Удалить подход" @click="exercise.sets.splice(setIndex, 1)">×</button>
          </div>
          <div class="card-actions">
            <button type="button" class="button small" :disabled="exercise.sets.length >= 30" @click="addSet(exerciseIndex)">+ Подход</button>
          </div>
        </div>
        <p v-if="message" class="form-message" role="status">{{ message }}</p>
        <div class="card-actions">
          <button type="button" class="button" @click="edited = null">Отмена</button>
          <button class="button primary push">Сохранить</button>
        </div>
      </form>
      <template v-else>
        <p class="muted">{{ labelDate(workout.workoutDate) }} · {{ kg(tonnage(workout)) }} кг · {{ duration(workout) }}</p>
        <div v-for="exercise in workout.exercises" :key="exercise.exerciseId" class="edit-card">
          <div class="card-heading">
            <strong>{{ exerciseName(state.exercises, exercise.exerciseId) }}</strong>
            <span v-if="exercise.sets.length" class="muted small-text">{{ kg(exercise.sets[0].weightKg) }} кг</span>
          </div>
          <ul v-if="exercise.sets.length" class="recorded-sets">
            <li v-for="(set, index) in exercise.sets" :key="index">
              <span>Подход {{ index + 1 }}</span>
              <strong>{{ set.reps }} повт.</strong>
            </li>
          </ul>
          <p v-else class="muted small-text">0 рабочих подходов</p>
        </div>
        <div class="card-actions">
          <button class="button danger" @click="confirming = true">Удалить</button>
          <button class="button primary push" @click="edit">Редактировать</button>
        </div>
      </template>
    </div>
  </DialogSheet>
</template>
