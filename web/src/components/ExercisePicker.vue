<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Exercise } from '../domain/types'

const props = defineProps<{ exercises: Exercise[]; exclude: string[] }>()
const emit = defineEmits<{ pick: [exercise: Exercise]; upsert: [exercise: Exercise] }>()
const query = ref('')
const trimmed = computed(() => query.value.trim())
const key = computed(() => trimmed.value.toLowerCase())
const available = computed(() => props.exercises.filter(exercise =>
  !exercise.isArchived && !props.exclude.includes(exercise.id) && exercise.name.toLowerCase().includes(key.value)))
const existing = computed(() => props.exercises.find(exercise => exercise.name.toLowerCase() === key.value))
const canCreate = computed(() => trimmed.value && [...trimmed.value].length <= 100 &&
  (!existing.value || (existing.value.isArchived && !props.exclude.includes(existing.value.id))))

function choose(exercise: Exercise) {
  emit('pick', exercise)
  query.value = ''
}

function create() {
  if (!canCreate.value) return
  const exercise = { id: existing.value?.id ?? crypto.randomUUID(), name: trimmed.value, isArchived: false }
  emit('upsert', exercise)
  choose(exercise)
}
</script>

<template>
  <div class="stack">
    <label class="field">
      <span>Упражнение</span>
      <input v-model="query" type="search" placeholder="Найти или создать" @keydown.enter.prevent="create">
    </label>
    <div v-if="available.length" class="picker-list">
      <button v-for="exercise in available" :key="exercise.id" class="button picker-option" type="button"
              @click="choose(exercise)">
        {{ exercise.name }} <span aria-hidden="true">+</span>
      </button>
    </div>
    <p v-else-if="!trimmed" class="muted small-text">Введите название нового упражнения.</p>
    <button v-if="canCreate" class="button primary" type="button" @click="create">
      {{ existing ? 'Вернуть' : 'Создать' }} «{{ trimmed }}»
    </button>
    <p v-else-if="[...trimmed].length > 100" class="form-message">Название должно содержать до 100 символов.</p>
  </div>
</template>
