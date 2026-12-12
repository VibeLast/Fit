<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  draftOf, exerciseName, kg, lastSets, newSet, newWorkoutExercise, priorSet, templateItems, tonnage,
} from '../domain/calc'
import type { Change, Exercise, State, Workout, WorkoutExercise, WorkoutSet } from '../domain/types'
import DialogSheet from './DialogSheet.vue'
import ExercisePicker from './ExercisePicker.vue'

const props = defineProps<{ workout: Workout; state: State }>()
const emit = defineEmits<{
  change: [change: Change, completed?: boolean]
}>()
type Field = 'weightKg' | 'reps'
const focused = ref<{ exerciseId: string; setIndex: number | null; field: Field } | null>(null)
const picker = ref<{ replaceId: string | null } | null>(null)
const finishing = ref(false)
const updateTemplate = ref(false)
const canceling = ref(false)
const message = ref('')
const expandedCompleted = ref(new Set<string>())
const totalSets = computed(() => props.workout.exercises.reduce((total, exercise) => total + exercise.sets.length, 0))
const completedSets = computed(() => props.workout.exercises.reduce((total, exercise) => total + exercise.sets.filter(set => set.completed).length, 0))
const completedExercises = computed(() => new Set(props.workout.exercises
  .filter(exercise => exercise.sets.length > 0 && exercise.sets.every(set => set.completed))
  .map(exercise => exercise.exerciseId)))
const template = computed(() => props.state.templates.find(item => item.id === props.workout.templateId))
const workoutItems = computed(() => templateItems(props.workout.exercises, template.value?.items ?? []))
const changedTemplate = computed(() => {
  const items = template.value?.items
  const current = workoutItems.value
  return items && (items.length !== current.length || items.some((item, index) =>
    item.exerciseId !== current[index].exerciseId || item.workingSetsCount !== current[index].workingSetsCount))
})
const canUpdateTemplate = computed(() => workoutItems.value.every(item => item.workingSetsCount <= 20))
const previous = computed(() => new Map(props.workout.exercises.map(exercise =>
  [exercise.exerciseId, lastSets(props.state, exercise.exerciseId)])))

watch(completedExercises, completed => {
  for (const id of expandedCompleted.value) {
    if (!completed.has(id)) expandedCompleted.value.delete(id)
  }
})

function isCollapsed(id: string) {
  return completedExercises.value.has(id) && !expandedCompleted.value.has(id)
}

function toggleExerciseCard(id: string) {
  if (expandedCompleted.value.has(id)) expandedCompleted.value.delete(id)
  else expandedCompleted.value.add(id)
}

function save(exercises: WorkoutExercise[], completed = false) {
  emit('change', { type: 'workout_save_active', payload: { ...draftOf(props.workout), exercises } }, completed)
}

function saveSets(id: string, sets: WorkoutSet[], completed = false) {
  save(props.workout.exercises.map(item => item.exerciseId === id ? { ...item, sets } : item), completed)
}

function editSet(exercise: WorkoutExercise, index: number | null, patch: Partial<WorkoutSet>, completed = false) {
  saveSets(exercise.exerciseId, exercise.sets.map((set, i) => index === null || i === index ? { ...set, ...patch } : set), completed)
}

function targetReps(id: string) {
  return template.value?.items.find(item => item.exerciseId === id)?.targetReps ?? 10
}

function toggle(exercise: WorkoutExercise, index: number) {
  const set = exercise.sets[index]
  if (!set.completed && set.reps === 0) {
    message.value = 'Укажите хотя бы один повтор.'
    return
  }
  message.value = ''
  editSet(exercise, index, { completed: !set.completed, completedAt: set.completed ? null : new Date().toISOString() }, !set.completed)
  if (!set.completed && exercise.sets.every((other, position) => position === index || other.completed)) {
    void nextTick(() => document.getElementById('exercise-summary-' + exercise.exerciseId)?.focus({ preventScroll: true }))
  }
}

function focus(event: FocusEvent, exerciseId: string, setIndex: number | null, field: Field) {
  focused.value = { exerciseId, setIndex, field }
  if (event.target instanceof HTMLInputElement) event.target.select()
}

function editInput(event: Event, exercise: WorkoutExercise, setIndex: number | null, field: Field) {
  if (!(event.target instanceof HTMLInputElement)) return
  const input = event.target.value.trim().replace(',', '.')
  if (!/^\d+(?:\.\d+)?$/.test(input)) return
  const value = Number(input)
  const set = exercise.sets[setIndex ?? 0]
  const valid = field === 'weightKg' ? value <= 2000 : Number.isInteger(value) && value <= 1000 && value >= Number(set.completed)
  if (!valid) {
    message.value = field === 'weightKg' ? 'Вес должен быть от 0 до 2000 кг.' : 'Укажите целое число повторов от 0 до 1000.'
    return
  }
  message.value = ''
  if (value !== set[field]) editSet(exercise, setIndex, { [field]: value })
}

function resetInput(event: FocusEvent, value: number) {
  if (event.target instanceof HTMLInputElement) event.target.value = String(value)
}

function adjust(exercise: WorkoutExercise, direction: number) {
  const current = focused.value
  if (!current || current.exerciseId !== exercise.exerciseId) return
  const set = exercise.sets[current.setIndex ?? 0]
  if (!set) return
  const field = current.field
  const value = field === 'weightKg'
    ? Math.max(0, Math.min(2000, Math.round((set.weightKg + direction * 2.5) * 100) / 100))
    : Math.max(Number(set.completed), Math.min(1000, set.reps + direction))
  editSet(exercise, current.setIndex, { [field]: value })
}

function addSet(exercise: WorkoutExercise) {
  if (exercise.sets.length >= 30) return
  const id = exercise.exerciseId
  const set = newSet(exercise.sets.length, targetReps(id), previous.value.get(id) ?? [], exercise.sets[0].weightKg)
  saveSets(id, [...exercise.sets, set])
}

function removeSet(exercise: WorkoutExercise, index: number) {
  if (exercise.sets.length <= 1) return
  focused.value = null
  saveSets(exercise.exerciseId, exercise.sets.filter((_, position) => position !== index))
}

function moveExercise(index: number, direction: number) {
  const exercises = [...props.workout.exercises]
  const target = index + direction
  if (target < 0 || target >= exercises.length) return
  const [exercise] = exercises.splice(index, 1)
  exercises.splice(target, 0, exercise)
  save(exercises)
}

function removeExercise(id: string) {
  if (props.workout.exercises.length <= 1) return
  focused.value = null
  save(props.workout.exercises.filter(exercise => exercise.exerciseId !== id))
}

function pickExercise(exercise: Exercise) {
  if (!picker.value) return
  const added = newWorkoutExercise(props.state, { exerciseId: exercise.id, targetReps: 10, workingSetsCount: 3 })
  const replacing = picker.value.replaceId
  save(replacing
    ? props.workout.exercises.map(item => item.exerciseId === replacing ? added : item)
    : [...props.workout.exercises, added])
  picker.value = null
}

function previousLabel(exerciseId: string, index: number) {
  const prior = priorSet(previous.value.get(exerciseId) ?? [], index)
  return prior ? `${kg(prior.weightKg)} × ${prior.reps}` : '—'
}

function openFinish() {
  updateTemplate.value = false
  finishing.value = true
}

function complete() {
  if (!completedSets.value) return
  emit('change', {
    type: 'workout_complete',
    payload: {
      ...draftOf(props.workout),
      finishedAt: new Date(Math.max(Date.now(), Date.parse(props.workout.startedAt))).toISOString(),
      updateTemplate: updateTemplate.value,
    },
  })
  finishing.value = false
}

function cancelWorkout() {
  canceling.value = false
  emit('change', { type: 'workout_delete', payload: { id: props.workout.id } })
}
</script>

<template>
  <section class="page-section">
    <div class="workout-heading">
      <h1>{{ workout.titleSnapshot }}</h1>
      <div class="card-heading">
        <span><strong>{{ completedSets }}</strong> из {{ totalSets }} подходов</span>
        <span><strong>{{ kg(tonnage(workout)) }}</strong> кг</span>
      </div>
      <div class="workout-track" aria-hidden="true">
        <div :style="{ width: (totalSets ? completedSets / totalSets * 100 : 0) + '%' }"></div>
      </div>
    </div>

    <article v-for="(exercise, exerciseIndex) in workout.exercises" :key="exercise.exerciseId" class="panel exercise-card"
             :class="{ 'exercise-collapsed': isCollapsed(exercise.exerciseId) }">
      <div class="card-heading">
        <button v-if="completedExercises.has(exercise.exerciseId)" :id="'exercise-summary-' + exercise.exerciseId"
                class="exercise-summary" type="button" :aria-expanded="!isCollapsed(exercise.exerciseId)"
                @click="toggleExerciseCard(exercise.exerciseId)">
          <strong>{{ exerciseName(state.exercises, exercise.exerciseId) }}</strong>
          <span class="exercise-status"><span aria-hidden="true">✓</span> Выполнено</span>
        </button>
        <h2 v-else>{{ exerciseName(state.exercises, exercise.exerciseId) }}</h2>
        <details v-if="!isCollapsed(exercise.exerciseId)" class="exercise-menu">
          <summary class="icon-button" aria-label="Действия с упражнением">···</summary>
          <div class="menu-list">
            <button type="button" :disabled="exerciseIndex === 0" @click="moveExercise(exerciseIndex, -1)">Вверх</button>
            <button type="button" :disabled="exerciseIndex === workout.exercises.length - 1" @click="moveExercise(exerciseIndex, 1)">Вниз</button>
            <button type="button" :disabled="workout.exercises.length >= 40" @click="picker = { replaceId: null }">Добавить упражнение</button>
            <button type="button" @click="picker = { replaceId: exercise.exerciseId }">Заменить</button>
            <button type="button" :disabled="workout.exercises.length <= 1" @click="removeExercise(exercise.exerciseId)">Убрать</button>
          </div>
        </details>
      </div>
      <template v-if="!isCollapsed(exercise.exerciseId)">
        <label class="field exercise-weight">
          <span>Рабочий вес, кг</span>
          <input :value="exercise.sets[0].weightKg" type="text" inputmode="decimal"
                 @focus="focus($event, exercise.exerciseId, null, 'weightKg')" @input="editInput($event, exercise, null, 'weightKg')"
                 @blur="resetInput($event, exercise.sets[0].weightKg)">
        </label>
        <div class="sets-grid set-heading" aria-hidden="true">
          <span>№</span><span>Прошлый</span>
          <span>Повторы</span><span></span><span></span>
        </div>
        <div v-for="(set, index) in exercise.sets" :key="index" class="sets-grid set-row" :class="{ 'set-done': set.completed }">
          <span class="set-index" :aria-label="'Подход ' + (index + 1)">{{ index + 1 }}</span>
          <span class="prior" :aria-label="'Прошлый раз: ' + previousLabel(exercise.exerciseId, index)">
            {{ previousLabel(exercise.exerciseId, index) }}
          </span>
          <input :value="set.reps" type="text" inputmode="numeric"
                 :aria-label="'Повторы, подход ' + (index + 1)"
                 @focus="focus($event, exercise.exerciseId, index, 'reps')" @input="editInput($event, exercise, index, 'reps')"
                 @blur="resetInput($event, set.reps)">
          <button class="check" :class="{ checked: set.completed }" :aria-pressed="set.completed"
                  :aria-label="'Выполнен подход ' + (index + 1)"
                  @click="toggle(exercise, index)">✓</button>
          <button v-if="exercise.sets.length > 1" class="icon-button remove-set"
                  :aria-label="'Удалить подход ' + (index + 1)" @click="removeSet(exercise, index)">×</button>
          <span v-else></span>
        </div>
        <div class="card-actions set-actions">
          <button class="button small" :disabled="exercise.sets.length >= 30" @click="addSet(exercise)">+ Подход</button>
          <template v-if="focused?.exerciseId === exercise.exerciseId">
            <button class="button small push" @pointerdown.prevent @click="adjust(exercise, -1)">{{ focused.field === 'weightKg' ? '−2,5 кг' : '−1' }}</button>
            <button class="button small" @pointerdown.prevent @click="adjust(exercise, 1)">{{ focused.field === 'weightKg' ? '+2,5 кг' : '+1' }}</button>
          </template>
        </div>
      </template>
    </article>

    <p v-if="message" class="form-message" role="status">{{ message }}</p>
    <button class="button wide" :disabled="workout.exercises.length >= 40" @click="picker = { replaceId: null }">+ Добавить упражнение</button>
    <button class="button primary wide" @click="openFinish">Завершить тренировку</button>
    <button class="button danger-filled wide" @click="canceling = true">Отменить тренировку</button>
  </section>

  <DialogSheet :open="picker !== null" :title="picker?.replaceId ? 'Заменить упражнение' : 'Добавить упражнение'"
               swipe-to-close @close="picker = null">
    <ExercisePicker v-if="picker" :exercises="state.exercises" :exclude="workout.exercises.map(exercise => exercise.exerciseId)"
                    @upsert="emit('change', { type: 'exercise_upsert', payload: $event })" @pick="pickExercise" />
  </DialogSheet>

  <DialogSheet :open="finishing" title="Завершить тренировку?" @close="finishing = false">
    <div class="stack">
      <p v-if="!completedSets" class="form-message">Отметьте хотя бы один подход, чтобы записать тренировку.</p>
      <p v-else>Выполнено {{ completedSets }} из {{ totalSets }} подходов.</p>
      <p v-if="completedSets && completedSets < totalSets" class="muted">При завершении будут отброшены подходы без отметки ({{ totalSets - completedSets }}).</p>
      <label v-if="changedTemplate && completedSets" class="check-label">
        <input v-model="updateTemplate" type="checkbox" :disabled="!canUpdateTemplate">
        <span>Сохранить изменения в шаблон дня</span>
      </label>
      <p v-if="changedTemplate && completedSets && !canUpdateTemplate" class="muted small-text">В упражнении шаблона помещается до 20 рабочих подходов.</p>
      <button class="button primary wide" :disabled="!completedSets" @click="complete">Сохранить тренировку</button>
    </div>
  </DialogSheet>

  <DialogSheet :open="canceling" title="Удалить тренировку" @close="canceling = false">
    <div class="card-actions">
      <button class="button cancel-delete" @click="canceling = false">Нет</button>
      <button class="button danger-filled" @click="cancelWorkout">Да</button>
    </div>
  </DialogSheet>
</template>
