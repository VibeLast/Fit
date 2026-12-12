<script setup lang="ts">
import { computed, ref } from 'vue'
import { exerciseName } from '../domain/calc'
import type { Change, Exercise, State, Template } from '../domain/types'
import DialogSheet from './DialogSheet.vue'
import ExercisePicker from './ExercisePicker.vue'

const props = defineProps<{ state: State }>()
const emit = defineEmits<{ change: [change: Change]; start: [template: Template] }>()
const editor = ref<Template | null>(null)
const catalogOpen = ref(false)
const catalogEditor = ref<Exercise | null>(null)
const exerciseToDelete = ref<Exercise | null>(null)
const templateToDelete = ref<Template | null>(null)
const error = ref('')
const catalogError = ref('')
const isNew = computed(() => !props.state.templates.some(template => template.id === editor.value?.id))

function openEditor(template?: Template) {
  error.value = ''
  editor.value = template
    ? { ...template, items: template.items.map(item => ({ ...item })) }
    : { id: crypto.randomUUID(), name: '', position: Math.max(-1, ...props.state.templates.map(item => item.position)) + 1, items: [] }
}

function moveDay(index: number, step: number) {
  const templates = [...props.state.templates]
  const target = index + step
  if (target < 0 || target >= templates.length) return
  const [moved] = templates.splice(index, 1)
  templates.splice(target, 0, moved)
  for (const [position, template] of templates.entries()) {
    if (template.position !== position) emit('change', { type: 'template_upsert', payload: { ...template, position } })
  }
}

function moveItem(index: number, step: number) {
  const items = editor.value?.items
  const target = index + step
  if (!items || target < 0 || target >= items.length) return
  const [moved] = items.splice(index, 1)
  items.splice(target, 0, moved)
}

function selectExercise(exercise: Exercise) {
  if (!editor.value || editor.value.items.length >= 40) return
  editor.value.items.push({ exerciseId: exercise.id, targetReps: 10, workingSetsCount: 3 })
}

function save() {
  const day = editor.value
  if (!day) return
  const name = day.name.trim()
  if (!name || [...name].length > 100) {
    error.value = 'Введите название до 100 символов.'
    return
  }
  if (!day.items.length || day.items.some(item =>
    !Number.isInteger(item.workingSetsCount) || item.workingSetsCount < 1 || item.workingSetsCount > 20 ||
    !Number.isInteger(item.targetReps) || item.targetReps < 1 || item.targetReps > 200)) {
    error.value = 'Добавьте упражнение. Для каждого задайте 1–20 рабочих подходов и 1–200 повторов.'
    return
  }
  emit('change', { type: 'template_upsert', payload: { ...day, name } })
  editor.value = null
}

function upsertExercise(exercise: Exercise) {
  emit('change', { type: 'exercise_upsert', payload: exercise })
}

function openExercise(exercise?: Exercise) {
  catalogError.value = ''
  exerciseToDelete.value = null
  catalogEditor.value = exercise ? { ...exercise } : { id: crypto.randomUUID(), name: '', isArchived: false }
}

function saveExercise() {
  const exercise = catalogEditor.value
  if (!exercise) return
  const name = exercise.name.trim()
  if (!name || [...name].length > 100) {
    catalogError.value = 'Введите название до 100 символов.'
    return
  }
  if (props.state.exercises.some(item => item.id !== exercise.id && item.name.toLowerCase() === name.toLowerCase())) {
    catalogError.value = 'Такое упражнение уже есть в справочнике.'
    return
  }
  upsertExercise({ ...exercise, name })
  catalogEditor.value = null
}

function deleteExercise() {
  if (!exerciseToDelete.value) return
  emit('change', { type: 'exercise_delete', payload: { id: exerciseToDelete.value.id } })
  exerciseToDelete.value = null
  catalogEditor.value = null
}

function deleteTemplate() {
  if (!templateToDelete.value) return
  emit('change', { type: 'template_delete', payload: { id: templateToDelete.value.id } })
  templateToDelete.value = null
}
</script>

<template>
  <section class="page-section">
    <div class="page-heading">
      <div><p class="eyebrow">Тренировки</p><h1>Мой сплит</h1></div>
      <button class="button" @click="catalogOpen = true">Справочник</button>
    </div>

    <div v-if="!state.templates.length" class="empty panel stack">
      <svg class="empty-barbell" viewBox="0 0 300 110" fill="none" aria-hidden="true">
        <g transform="rotate(-12 150 55)">
          <path d="M12 55H288" stroke="currentColor" stroke-width="9" stroke-linecap="round"/>
          <path d="M64 19V91M236 19V91" stroke="var(--accent)" stroke-width="23" stroke-linecap="round"/>
          <path d="M40 32V78M260 32V78" stroke="currentColor" stroke-width="13" stroke-linecap="round"/>
        </g>
      </svg>
      <h2>Первый день сплита</h2>
      <p>Соберите день из своих упражнений и задайте число рабочих подходов.</p>
      <button class="button primary wide" @click="openEditor()">Создать день</button>
    </div>

    <template v-else>
      <article v-for="(template, index) in state.templates" :key="template.id" class="panel day-card">
        <div class="card-heading">
          <span class="eyebrow">День {{ String(index + 1).padStart(2, '0') }}</span>
          <div class="inline-actions">
            <button class="icon-button" :disabled="index === 0" :aria-label="'Выше: ' + template.name" @click="moveDay(index, -1)">↑</button>
            <button class="icon-button" :disabled="index === state.templates.length - 1" :aria-label="'Ниже: ' + template.name" @click="moveDay(index, 1)">↓</button>
          </div>
        </div>
        <h2>{{ template.name }}</h2>
        <p class="day-list">{{ template.items.map(item => exerciseName(state.exercises, item.exerciseId)).join(' · ') }}</p>
        <div class="card-actions">
          <button class="button" @click="openEditor(template)">Править</button>
          <button class="icon-button" :aria-label="'Удалить ' + template.name" @click="templateToDelete = template">×</button>
          <button class="button primary push" @click="emit('start', template)">Начать <span aria-hidden="true">→</span></button>
        </div>
      </article>
      <button class="button wide" @click="openEditor()">+ Новый день</button>
    </template>
  </section>

  <DialogSheet :open="editor !== null" :title="isNew ? 'Новый день' : 'Изменить день'" @close="editor = null">
    <form v-if="editor" class="stack" @submit.prevent="save">
      <label class="field"><span>Название дня</span><input v-model="editor.name" placeholder="Например, Спина" required></label>
      <div v-for="(item, index) in editor.items" :key="item.exerciseId" class="edit-card">
        <div class="card-heading">
          <strong>{{ exerciseName(state.exercises, item.exerciseId) }}</strong>
          <div class="inline-actions">
            <button class="icon-button" type="button" :disabled="index === 0" aria-label="Выше" @click="moveItem(index, -1)">↑</button>
            <button class="icon-button" type="button" :disabled="index === editor.items.length - 1" aria-label="Ниже" @click="moveItem(index, 1)">↓</button>
            <button class="icon-button" type="button" aria-label="Убрать упражнение" @click="editor.items.splice(index, 1)">×</button>
          </div>
        </div>
        <div class="two-col">
          <label class="field"><span>Рабочие подходы</span><input v-model.number="item.workingSetsCount" type="number" inputmode="numeric" min="1" max="20" required></label>
          <label class="field"><span>Цель, повторы</span><input v-model.number="item.targetReps" type="number" inputmode="numeric" min="1" max="200" required></label>
        </div>
      </div>
      <ExercisePicker v-if="editor.items.length < 40" :exercises="state.exercises" :exclude="editor.items.map(item => item.exerciseId)"
                      @pick="selectExercise" @upsert="upsertExercise" />
      <p v-if="error" class="form-message" role="status">{{ error }}</p>
      <button class="button primary wide">Сохранить день</button>
    </form>
  </DialogSheet>

  <DialogSheet :open="catalogOpen" title="Справочник" :swipe-to-close="!catalogEditor && !exerciseToDelete"
               @close="catalogOpen = false; catalogEditor = null; exerciseToDelete = null">
    <div class="stack">
      <template v-if="exerciseToDelete">
        <p>Убрать «{{ exerciseToDelete.name }}» из справочника? Упражнение из сохранённых тренировок или шаблонов попадёт в архив.</p>
        <div class="card-actions">
          <button class="button" @click="exerciseToDelete = null">Отмена</button>
          <button class="button danger" @click="deleteExercise">Убрать</button>
        </div>
      </template>
      <form v-else-if="catalogEditor" class="stack" @submit.prevent="saveExercise">
        <label class="field"><span>Название упражнения</span><input v-model="catalogEditor.name" required></label>
        <p v-if="catalogError" class="form-message" role="status">{{ catalogError }}</p>
        <div class="card-actions">
          <button type="button" class="button" @click="catalogEditor = null">Назад</button>
          <button class="button primary push">Сохранить</button>
        </div>
      </form>
      <template v-else>
        <button class="button primary" @click="openExercise()">+ Упражнение</button>
        <div v-for="exercise in state.exercises" :key="exercise.id" class="catalog-row">
          <div><strong>{{ exercise.name }}</strong><small v-if="exercise.isArchived">Архив</small></div>
          <div class="inline-actions">
            <button v-if="exercise.isArchived" class="button small" @click="upsertExercise({ ...exercise, isArchived: false })">Вернуть</button>
            <button v-else class="icon-button" :aria-label="'Убрать ' + exercise.name" @click="exerciseToDelete = exercise">×</button>
            <button class="icon-button" :aria-label="'Править ' + exercise.name" @click="openExercise(exercise)">✎</button>
          </div>
        </div>
        <p v-if="!state.exercises.length" class="muted">Упражнения появятся здесь после добавления.</p>
      </template>
    </div>
  </DialogSheet>

  <DialogSheet :open="templateToDelete !== null" title="Удалить день?" @close="templateToDelete = null">
    <p>Шаблон «{{ templateToDelete?.name }}» будет удалён.</p>
    <div class="card-actions">
      <button class="button" @click="templateToDelete = null">Отмена</button>
      <button class="button danger" @click="deleteTemplate">Удалить день</button>
    </div>
  </DialogSheet>
</template>
