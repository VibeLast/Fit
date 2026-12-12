<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { exerciseMetrics, kg, labelDate } from '../domain/calc'
import type { BodyWeight, Change, State } from '../domain/types'
import DialogSheet from './DialogSheet.vue'
import SvgTrendChart from './SvgTrendChart.vue'

const props = defineProps<{ state: State }>()
const emit = defineEmits<{ change: [change: Change] }>()
const picked = ref('')
const selected = computed(() => props.state.exercises.find(exercise => exercise.id === picked.value) ?? props.state.exercises[0])
const desiredDate = ref(props.state.today)
const weight = ref('')
const error = ref('')
const weightField = ref<HTMLInputElement | null>(null)
const deleting = ref<BodyWeight | null>(null)

watch(() => props.state.today, (today, previous) => {
  if (desiredDate.value === previous) desiredDate.value = today
})

const rows = computed(() => {
  const result = []
  for (const workout of [...props.state.workouts].reverse()) {
    const item = workout.exercises.find(exercise => exercise.exerciseId === selected.value?.id)
    if (item?.sets.length) result.push({ date: workout.workoutDate, ...exerciseMetrics(item.sets) })
  }
  return result
})
const record = computed(() => props.state.summary.records.find(record => record.exerciseId === selected.value?.id))
const bodyPoints = computed(() => [...props.state.bodyWeights].reverse().map(item => ({ date: item.measuredDate, value: item.weightKg })))

function chartPoints(metric: 'maxWorkingWeightKg' | 'estimated1RMKg' | 'tonnageKg') {
  return rows.value.flatMap(row => {
    const value = row[metric]
    return value === null ? [] : [{ date: row.date, value }]
  })
}

function saveWeight() {
  const value = Number(weight.value.trim().replace(',', '.'))
  if (!desiredDate.value || !Number.isFinite(value) || value < 20 || value > 400) {
    error.value = 'Введите вес от 20 до 400 кг и дату замера.'
    return
  }
  const existing = props.state.bodyWeights.find(item => item.measuredDate === desiredDate.value)
  emit('change', { type: 'body_weight_upsert', payload: {
    id: existing?.id ?? crypto.randomUUID(), measuredDate: desiredDate.value, weightKg: value,
  } })
  desiredDate.value = props.state.today
  weight.value = ''
  error.value = ''
}

function edit(item: BodyWeight) {
  desiredDate.value = item.measuredDate
  weight.value = String(item.weightKg)
  void nextTick(() => { weightField.value?.focus(); weightField.value?.select() })
}

function remove() {
  if (!deleting.value) return
  emit('change', { type: 'body_weight_delete', payload: { id: deleting.value.id } })
  deleting.value = null
}
</script>

<template>
  <section class="page-section">
    <div class="page-heading"><div><p class="eyebrow">Сводка и рекорды</p><h1>Прогресс</h1></div></div>
    <dl class="stats-grid">
      <div class="panel stat"><dt>За неделю</dt><dd>{{ state.summary.workoutsThisWeek }}</dd></div>
      <div class="panel stat"><dt>За 30 дней</dt><dd>{{ state.summary.workoutsLast30Days }}</dd></div>
      <div class="panel stat"><dt>Серия недель</dt><dd>{{ state.summary.streakWeeks }}</dd></div>
      <div class="panel stat"><dt>Тоннаж за 30 дней</dt><dd>{{ kg(state.summary.tonnageLast30Days) }} <small>кг</small></dd></div>
    </dl>

    <section class="panel stack">
      <h2>Упражнения</h2>
      <template v-if="selected">
        <label class="field">
          <span>Выберите упражнение</span>
          <select :value="selected.id" @change="picked = ($event.target as HTMLSelectElement).value">
            <option v-for="exercise in state.exercises" :key="exercise.id" :value="exercise.id">
              {{ exercise.name }}{{ exercise.isArchived ? ' · архив' : '' }}
            </option>
          </select>
        </label>
        <div v-if="record" class="pr-row">
          <div v-if="record.bestWeightPR"><span class="tag">PR</span> {{ kg(record.bestWeightPR.weightKg) }} кг × {{ record.bestWeightPR.reps }}</div>
          <div v-if="record.best1RMPR !== null"><span class="tag">PR 1ПМ</span> {{ kg(record.best1RMPR) }} кг</div>
        </div>
        <SvgTrendChart title="Рабочий вес" :points="chartPoints('maxWorkingWeightKg')" />
        <SvgTrendChart title="Расчётный 1ПМ" :points="chartPoints('estimated1RMKg')" />
        <SvgTrendChart title="Тоннаж" :points="chartPoints('tonnageKg')" />
      </template>
      <p v-else class="muted">Добавьте упражнение в справочник, чтобы отслеживать его показатели.</p>
    </section>

    <section class="panel stack">
      <h2>Вес тела</h2>
      <form class="stack" @submit.prevent="saveWeight">
        <div class="two-col">
          <label class="field"><span>Дата замера</span><input v-model="desiredDate" type="date" required></label>
          <label class="field"><span>Вес, кг</span><input ref="weightField" v-model="weight" type="text" inputmode="decimal" placeholder="Например, 72,5" required></label>
        </div>
        <p v-if="error" class="form-message" role="status">{{ error }}</p>
        <button class="button primary wide">Сохранить замер</button>
      </form>
      <SvgTrendChart title="Динамика веса" :points="bodyPoints" />
      <details v-if="state.bodyWeights.length" class="weight-log">
        <summary>Журнал замеров</summary>
        <div v-for="item in state.bodyWeights" :key="item.id" class="catalog-row">
          <div><strong>{{ kg(item.weightKg) }} кг</strong><small>{{ labelDate(item.measuredDate) }}</small></div>
          <div class="inline-actions">
            <button type="button" class="icon-button" aria-label="Изменить замер" @click="edit(item)">✎</button>
            <button type="button" class="icon-button" aria-label="Удалить замер" @click="deleting = item">×</button>
          </div>
        </div>
      </details>
    </section>
  </section>

  <DialogSheet :open="deleting !== null" title="Удалить замер?" @close="deleting = null">
    <p v-if="deleting">{{ labelDate(deleting.measuredDate) }} · {{ kg(deleting.weightKg) }} кг</p>
    <div class="card-actions">
      <button class="button" @click="deleting = null">Отмена</button>
      <button class="button danger" @click="remove">Удалить замер</button>
    </div>
  </DialogSheet>
</template>
