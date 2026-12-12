<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import type { RestTimer } from '../domain/types'

const props = defineProps<{ timer: RestTimer }>()
const emit = defineEmits<{ adjust: [seconds: number]; skip: []; finished: [] }>()
const now = ref(Date.now())
let tick: number
let alertedEnd = 0
const seconds = computed(() => Math.max(0, Math.ceil((props.timer.endsAtMs - now.value) / 1000)))
const time = computed(() => `${Math.floor(seconds.value / 60)}:${String(seconds.value % 60).padStart(2, '0')}`)
const progress = computed(() => Math.min(100, Math.max(0, (props.timer.endsAtMs - now.value) / props.timer.durationMs * 100)))

watch([seconds, () => props.timer.endsAtMs], ([left, end]) => {
  if (left === 0 && alertedEnd !== end) {
    alertedEnd = end
    emit('finished')
  }
}, { immediate: true })

onMounted(() => { tick = window.setInterval(() => { now.value = Date.now() }, 200) })
onUnmounted(() => window.clearInterval(tick))
</script>

<template>
  <aside class="rest-bar" :class="{ 'rest-finished': !seconds }" aria-label="Таймер отдыха">
    <div class="rest-track" aria-hidden="true"><div :style="{ width: progress + '%' }"></div></div>
    <div class="rest-row">
      <div class="rest-info">
        <span>{{ seconds ? 'Отдых' : 'Отдых окончен' }}</span>
        <strong role="timer">{{ time }}</strong>
      </div>
      <button class="button small" :disabled="!seconds" @click="emit('adjust', -15)">−15 с</button>
      <button class="button small" @click="emit('adjust', 30)">+30 с</button>
      <button class="icon-button" :aria-label="seconds ? 'Пропустить отдых' : 'Закрыть таймер'" @click="emit('skip')">×</button>
    </div>
  </aside>
</template>
