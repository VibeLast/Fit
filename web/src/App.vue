<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { ApiError, WorkoutAPI } from './api/client'
import { isUserId } from './api/guards'
import { newWorkoutExercise, parseUTCOffset, utcOffsetInput } from './domain/calc'
import type { Change, Session, Template } from './domain/types'
import { connectOffline } from './offline/sync'
import { useWakeLock } from './offline/wakelock'
import ActiveWorkout from './components/ActiveWorkout.vue'
import DaysTab from './components/DaysTab.vue'
import DialogSheet from './components/DialogSheet.vue'
import HistoryTab from './components/HistoryTab.vue'
import KeyboardDismiss from './components/KeyboardDismiss.vue'
import PwaLoginScreen from './components/PwaLoginScreen.vue'
import RestTimerBar from './components/RestTimerBar.vue'
import StatsTab from './components/StatsTab.vue'

const userKey = 'workout-active-user'
const csrfKey = 'workout-csrf-token'
const tabs = [
  { key: 'workout', name: 'Тренировка', icon: 'M6 8v8m12-8v8M3 10v4m18-4v4M6 12h12' },
  { key: 'history', name: 'История', icon: 'M12 7v5l3 2M4.6 9a8 8 0 1 1-.2 5M3 5.5V10h4.5' },
  { key: 'progress', name: 'Прогресс', icon: 'M5 19V5m0 14h14M8 15l4-4 3 2 4-6' },
] as const
const tab = ref<(typeof tabs)[number]['key']>('workout')
const local = shallowRef<ReturnType<typeof connectOffline> | null>(null)
const session = shallowRef<Session | null>(null)
const state = computed(() => local.value?.view.value ?? null)
const timer = computed(() => local.value?.timer.value ?? null)
const phase = ref<'loading' | 'login' | 'app' | 'tma-error'>('loading')
const entryMessage = ref('')
const settingsOpen = ref(false)
const settingsError = ref('')
const restSeconds = ref(90)
const utcOffset = ref('')
const logoutBusy = ref(false)
const discardOpen = ref(false)
const viewport = ref<HTMLElement | null>(null)
let clock: number
let initData = ''
let booting = false
let initialUTCOffset = ''

useWakeLock(() => Boolean(state.value?.activeWorkout && tab.value === 'workout'))

function telegramReady() {
  const app = window.Telegram?.WebApp
  if (!app?.initData) return
  app.ready()
  app.expand()
}

function feedback(finished = false) {
  const app = window.Telegram?.WebApp
  if (app?.initData && app.HapticFeedback) {
    if (finished) app.HapticFeedback.notificationOccurred('success')
    else app.HapticFeedback.impactOccurred('light')
  } else {
    navigator.vibrate?.(finished ? [90, 60, 90] : 18)
  }
}

function saveSession(value: Session) {
  session.value = value
  if (value.authMode !== 'pwa') return
  try {
    localStorage.setItem(userKey, value.userId)
    if (value.csrfToken) localStorage.setItem(csrfKey, value.csrfToken)
    else localStorage.removeItem(csrfKey)
  } catch {
    // The active session can still use IndexedDB if localStorage is unavailable.
  }
}

function exit(message: string) {
  const userId = local.value?.userId
  local.value?.close()
  local.value = null
  session.value = null
  settingsOpen.value = false
  discardOpen.value = false
  if (!initData && userId) {
    try {
      if (localStorage.getItem(userKey) === userId) {
        localStorage.removeItem(userKey)
        localStorage.removeItem(csrfKey)
      }
    } catch {
      // Storage can be disabled in the browser.
    }
  }
  entryMessage.value = message
  phase.value = initData ? 'tma-error' : 'login'
}

async function open(userId: string, initial: Session | null) {
  local.value?.close()
  if (initial) saveSession(initial)
  const connection = connectOffline(
    userId, initData, initial, saveSession,
    error => exit(initData && error.status === 401 ? 'Откройте приложение заново через бота.' : error.message),
  )
  local.value = connection
  phase.value = 'app'
  try {
    await connection.load()
    void connection.flush(true)
  } catch {
    entryMessage.value = 'Хранилище браузера недоступно. Разрешите хранение данных для сайта и повторите.'
  }
}

async function boot() {
  if (booting) return
  booting = true
  entryMessage.value = ''
  phase.value = 'loading'
  try {
    initData = window.Telegram?.WebApp?.initData ||
      new URLSearchParams(location.hash.slice(1)).get('tgWebAppData') || ''
    if (!initData) {
      let cachedId: string | null = null
      try { cachedId = localStorage.getItem(userKey) } catch { /* use the server session */ }
      if (isUserId(cachedId)) {
        await open(cachedId, null)
        return
      }
    }
    const identity = await new WorkoutAPI(initData).me()
    await open(identity.userId, identity)
  } catch (error) {
    const message = error instanceof ApiError
      ? error.status === 401 && !initData ? '' : error.message
      : 'Связь с сервером недоступна. Попробуйте ещё раз.'
    exit(message)
  } finally {
    booting = false
  }
}

function switchTab(next: (typeof tabs)[number]['key']) {
  tab.value = next
  viewport.value?.scrollTo(0, 0)
}

function start(template: Template) {
  if (!state.value || state.value.activeWorkout) return
  const snapshot = state.value
  change({ type: 'workout_save_active', payload: {
    id: crypto.randomUUID(), templateId: template.id, titleSnapshot: template.name,
    workoutDate: snapshot.today, startedAt: new Date().toISOString(),
    exercises: template.items.map(item => newWorkoutExercise(snapshot, item)),
  } })
  switchTab('workout')
}

function change(value: Change, completed = false) {
  const connection = local.value
  if (!connection || !state.value) return
  const cancelingWorkout = value.type === 'workout_delete' && state.value.activeWorkout?.id === value.payload.id
  if (completed) {
    const durationMs = state.value.settings.restSeconds * 1000
    connection.stage(value, { durationMs, endsAtMs: Date.now() + durationMs })
    feedback()
  } else {
    connection.stage(value)
  }
  if (value.type === 'workout_complete') switchTab('history')
  if (cancelingWorkout) switchTab('workout')
}

function adjustTimer(seconds: number) {
  if (!timer.value) return
  const now = Date.now()
  const endsAtMs = Math.max(now, Math.max(timer.value.endsAtMs, now) + seconds * 1000)
  const durationMs = Math.max(timer.value.durationMs + seconds * 1000, endsAtMs - now, 1)
  local.value?.stage(null, { endsAtMs, durationMs })
}

function openSettings() {
  if (!state.value) return
  restSeconds.value = state.value.settings.restSeconds
  initialUTCOffset = utcOffsetInput(state.value.settings.timeZone)
  utcOffset.value = initialUTCOffset
  settingsError.value = ''
  settingsOpen.value = true
}

function saveSettings() {
  if (!Number.isInteger(restSeconds.value) || restSeconds.value < 15 || restSeconds.value > 600) {
    settingsError.value = 'Укажите отдых от 15 до 600 секунд.'
    return
  }
  const offset = parseUTCOffset(utcOffset.value)
  if (offset === null && utcOffset.value.trim() !== initialUTCOffset) {
    settingsError.value = 'Укажите целое смещение UTC от −12 до +14.'
    return
  }
  const timeZone = offset === null ? {} : { timeZone: 'UTC' + (offset < 0 ? offset : '+' + offset) }
  change({ type: 'settings_update', payload: { restSeconds: restSeconds.value, ...timeZone } })
  settingsOpen.value = false
}

async function logout() {
  if (!local.value || logoutBusy.value) return
  logoutBusy.value = true
  try {
    await local.value.logout()
    exit('')
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) exit('')
    else settingsError.value = 'Связь с сервером недоступна. Повторите выход после подключения.'
  } finally {
    logoutBusy.value = false
  }
}

const status = computed(() => {
  if (!local.value) return ''
  const { connection, pending, storageError, conflict } = local.value
  if (storageError.value) return 'Ошибка сохранения'
  if (conflict.value) return 'Синхронизация приостановлена'
  if (connection.value === 'offline') return `Офлайн · сохранено на устройстве (${pending.value})`
  if (connection.value === 'syncing' || pending.value) return `Синхронизация${pending.value ? ` (${pending.value})` : '…'}`
  return 'Синхронизировано'
})

function syncOnReturn() {
  if (local.value) {
    local.value.clock.value++
    void local.value.flush(true)
  }
}
const visibilityChanged = () => { if (document.visibilityState === 'visible') syncOnReturn() }

function accountChanged(event: StorageEvent) {
  if (initData || !local.value || (event.key !== userKey && event.key !== null)) return
  if (event.newValue !== local.value.userId) {
    exit('')
    if (isUserId(event.newValue)) void boot()
  }
}

onMounted(() => {
  telegramReady()
  document.getElementById('telegram-sdk')?.addEventListener('load', telegramReady, { once: true })
  window.addEventListener('online', syncOnReturn)
  window.addEventListener('offline', syncOnReturn)
  window.addEventListener('storage', accountChanged)
  document.addEventListener('visibilitychange', visibilityChanged)
  clock = window.setInterval(() => { if (local.value) local.value.clock.value++ }, 60_000)
  void boot()
})
onUnmounted(() => {
  window.removeEventListener('online', syncOnReturn)
  window.removeEventListener('offline', syncOnReturn)
  window.removeEventListener('storage', accountChanged)
  document.getElementById('telegram-sdk')?.removeEventListener('load', telegramReady)
  document.removeEventListener('visibilitychange', visibilityChanged)
  window.clearInterval(clock)
  local.value?.close()
})
</script>

<template>
  <PwaLoginScreen v-if="phase === 'login'" :message="entryMessage" @login="open($event.userId, $event)" />
  <main v-else-if="!state || phase !== 'app'" class="entry">
    <section class="entry-card stack">
      <img class="entry-icon" src="/icons/fit-192.png" width="72" height="72" alt="">
      <h1>Тренировки</h1>
      <p role="status">{{ entryMessage || (local?.connection.value === 'offline' ? 'Подключитесь к сети для первой загрузки.' : 'Загружаем данные…') }}</p>
      <button v-if="entryMessage || local?.connection.value === 'offline'" class="button primary wide" @click="boot">Повторить</button>
    </section>
  </main>
  <div v-else class="mobile-shell" :class="{ 'telegram-theme': initData }">
    <header class="app-header">
      <div class="topbar">
        <span class="app-name"><img src="/icons/fit-192.png" width="30" height="30" alt=""> Тренировки</span>
        <div class="header-right">
          <span class="sync-state" :class="{ waiting: local?.connection.value === 'offline' || local?.pending.value, problem: local?.storageError.value || local?.conflict.value }"><span aria-hidden="true"></span>{{ status }}</span>
          <button type="button" class="icon-button settings-button" aria-label="Настройки" @click="openSettings">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M5 7h14M5 17h14"/><circle cx="9" cy="7" r="2.2"/><circle cx="15" cy="17" r="2.2"/></svg>
          </button>
        </div>
      </div>
      <div v-if="local?.conflict.value || local?.storageError.value" class="sync-notice">
        <p role="status">{{ local.conflict.value?.message || local.storageError.value }}</p>
        <div class="inline-actions">
          <button class="button small" @click="local?.retrySync()">Повторить</button>
          <button v-if="local.conflict.value?.opId" class="button small" @click="discardOpen = true">Пропустить</button>
        </div>
      </div>
    </header>

    <main ref="viewport" class="page-viewport">
      <div v-if="state.activeWorkout && tab !== 'workout'" class="resume-banner">
        <button class="button wide" @click="switchTab('workout')"><span>{{ state.activeWorkout.titleSnapshot }}</span><strong>Продолжить →</strong></button>
      </div>
      <ActiveWorkout v-if="tab === 'workout' && state.activeWorkout" :key="state.activeWorkout.id"
                     :state="state" :workout="state.activeWorkout" @change="change" />
      <DaysTab v-else-if="tab === 'workout'" :state="state" @change="change" @start="start" />
      <HistoryTab v-else-if="tab === 'history' && local" :state="state" :load-older="local.history" @change="change" />
      <StatsTab v-else :state="state" @change="change" />
    </main>

    <RestTimerBar v-if="timer" :timer="timer" @adjust="adjustTimer" @skip="local?.stage(null, null)" @finished="feedback(true)" />
    <nav class="bottom-nav" aria-label="Разделы">
      <button v-for="item in tabs" :key="item.key" :class="{ selected: tab === item.key }"
              :aria-current="tab === item.key ? 'page' : undefined" @click="switchTab(item.key)">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="item.icon" /></svg>
        <span>{{ item.name }}</span>
      </button>
    </nav>

    <DialogSheet :open="settingsOpen" title="Настройки" @close="settingsOpen = false">
      <form class="stack" @submit.prevent="saveSettings">
        <label class="field"><span>Отдых между подходами, секунд</span><input v-model.number="restSeconds" type="number" inputmode="numeric" min="15" max="600" required></label>
        <label class="field"><span>Смещение от UTC, часы</span><input v-model="utcOffset" type="text" placeholder="+3" autocomplete="off"></label>
        <p v-if="settingsError" class="form-message" role="status">{{ settingsError }}</p>
        <button class="button primary wide">Сохранить настройки</button>
        <p v-if="session?.csrfToken && local?.pending.value" class="muted small-text">Для отправки {{ local.pending.value }} сохранённых изменений после выхода войдите в этот же аккаунт.</p>
        <button v-if="session?.csrfToken" type="button" class="button wide" :disabled="logoutBusy" @click="logout">Выйти</button>
      </form>
    </DialogSheet>

    <DialogSheet :open="discardOpen" title="Пропустить изменение?" @close="discardOpen = false">
      <p>Отклонённое изменение будет удалено из очереди на этом устройстве.</p>
      <div class="card-actions">
        <button class="button" @click="discardOpen = false">Отмена</button>
        <button class="button danger" @click="local?.discard(); discardOpen = false">Пропустить</button>
      </div>
    </DialogSheet>
  </div>
  <KeyboardDismiss />
</template>
