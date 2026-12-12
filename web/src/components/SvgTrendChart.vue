<script setup lang="ts">
import { computed } from 'vue'
import { kg, labelDate } from '../domain/calc'

const props = defineProps<{ title: string; points: { date: string; value: number }[] }>()
const width = 360
const height = 145
const left = 44
const right = width - 14
const top = 14
const bottom = height - 31

const chart = computed(() => {
  const values = props.points.map(point => point.value)
  const min = Math.min(...values)
  const max = Math.max(...values)
  const offset = Math.max(0.5, (max - min) * 0.1, max * 0.01)
  const lower = Math.max(0, min - offset)
  const upper = max + offset
  const scaleY = (value: number) => bottom - (bottom - top) * ((value - lower) / (upper - lower))
  const points = props.points.map((point, index) => ({
    ...point, x: props.points.length === 1 ? (left + right) / 2 : left + (right - left) * index / (props.points.length - 1),
    y: scaleY(point.value),
  }))
  const ticks = min === max ? [min] : [min, max]
  const line = points.map(point => point.x + ',' + point.y).join(' ')
  return { points, line, ticks: ticks.map(value => ({ value, y: scaleY(value) })) }
})

const shortDate = (date: string) => date.slice(8, 10) + '.' + date.slice(5, 7)
</script>

<template>
  <div class="trend">
    <div class="card-heading">
      <h3>{{ title }}</h3>
      <strong v-if="points.length">{{ kg(points[points.length - 1].value) }} <small>кг</small></strong>
    </div>
    <svg v-if="points.length" :viewBox="`0 0 ${width} ${height}`" role="img" :aria-label="title + ' по датам'">
      <line :x1="left" :x2="right" :y1="bottom" :y2="bottom" class="chart-grid" />
      <template v-for="tick in chart.ticks" :key="tick.value">
        <line :x1="left" :x2="right" :y1="tick.y" :y2="tick.y" class="chart-grid dashed" />
        <text :x="left - 7" :y="tick.y + 4" text-anchor="end">{{ kg(tick.value) }}</text>
      </template>
      <polygon v-if="points.length > 1" class="chart-area" :points="left + ',' + bottom + ' ' + chart.line + ' ' + right + ',' + bottom" />
      <polyline :points="chart.line" class="chart-line" />
      <circle v-for="(point, index) in chart.points" :key="index" :cx="point.x" :cy="point.y" :r="points.length > 40 ? 2 : 3.5" class="chart-point">
        <title>{{ labelDate(point.date) }} · {{ kg(point.value) }} кг</title>
      </circle>
      <text :x="points.length === 1 ? chart.points[0].x : left" :y="height - 10" :text-anchor="points.length === 1 ? 'middle' : 'start'">
        {{ shortDate(points[0].date) }}
      </text>
      <text v-if="points.length > 1" :x="right" :y="height - 10" text-anchor="end">{{ shortDate(points[points.length - 1].date) }}</text>
    </svg>
    <p v-else class="muted small-text">Пока нет данных для графика.</p>
  </div>
</template>
