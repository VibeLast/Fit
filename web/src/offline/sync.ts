import { computed, ref, shallowRef } from 'vue'
import { ApiError, WorkoutAPI } from '../api/client'
import type { StateResponse } from '../api/guards'
import { applyChange, summarize, todayIn } from '../domain/calc'
import type { Change, Operation, OutboxItem, RestTimer, Session, Workout } from '../domain/types'
import { discardOperation, openDB, project, readCache, saveLocal, saveRemote } from './db'
import type { Cache } from './db'

interface Staged {
  operation: Operation | null
  draft: { workout: Workout | null; timer: RestTimer | null }
}

function batchOf(items: OutboxItem[]) {
  const encoder = new TextEncoder()
  const batch: OutboxItem[] = []
  let bytes = 18
  for (const item of items) {
    const size = encoder.encode(JSON.stringify(item.operation)).length + 1
    if (batch.length > 0 && (batch.length >= 100 || bytes + size > 256 * 1024)) break
    bytes += size
    batch.push(item)
  }
  return batch
}

export function connectOffline(
  userId: string,
  initData: string,
  initial: Session | null,
  onSession: (session: Session) => void,
  onExpired: (error: ApiError) => void,
) {
  const api = new WorkoutAPI(initData, userId)
  const db = openDB(userId)
  const abort = new AbortController()
  const cache = shallowRef<Cache | null>(null)
  const staged = shallowRef<Staged[]>([])
  const connection = ref<'ready' | 'syncing' | 'offline'>('ready')
  const storageError = ref('')
  const conflict = shallowRef<{ message: string; opId: string | null } | null>(null)
  const clock = ref(0)
  let verified = initial !== null
  let writing = false
  let inFlight: Promise<void> | null = null
  let local = Promise.resolve()
  let retry: number | undefined
  let retryDelay = 5_000
  if (initial) api.setCSRF(initial.csrfToken)

  const projected = computed(() => {
    if (!cache.value?.snapshot) return null
    let result = project(cache.value.snapshot, cache.value.outbox)
    for (const item of staged.value) {
      if (item.operation) result = applyChange(result, item.operation)
    }
    return result
  })
  const view = computed(() => {
    const state = projected.value
    if (!state) return null
    void clock.value
    let today = state.today
    try {
      today = todayIn(state.settings.timeZone)
    } catch {
      // The server date remains available if a browser lacks this time zone.
    }
    return { ...state, today, summary: summarize(state.workouts, state.summary, today) }
  })
  const timer = computed(() => {
    const record = staged.value.at(-1)?.draft ?? cache.value?.draft
    return record?.workout && record.workout.id === projected.value?.activeWorkout?.id ? record.timer : null
  })
  const pending = computed(() => (cache.value?.outbox.length ?? 0) + staged.value.filter(item => item.operation).length)

  function serialize(action: (database: IDBDatabase) => Promise<void>) {
    const result = local.then(async () => action(await db))
    local = result.catch(() => {})
    return result
  }

  function load() {
    return serialize(async database => {
      cache.value = await readCache(database)
      if (!staged.value.length) storageError.value = ''
    })
  }

  function stage(change: Change | null, nextTimer?: RestTimer | null) {
    const state = projected.value
    if (!state || abort.signal.aborted) return
    const operation = change ? { ...change, opId: crypto.randomUUID() } : null
    const workout = (operation ? applyChange(state, operation) : state).activeWorkout
    const next = nextTimer === undefined && workout?.id === state.activeWorkout?.id ? timer.value : nextTimer
    staged.value = [...staged.value, { operation, draft: { workout, timer: workout ? next ?? null : null } }]
    void persist()
  }

  async function persist() {
    if (writing || abort.signal.aborted || staged.value.length === 0) return
    writing = true
    let committed = false
    try {
      await serialize(async database => {
        while (staged.value.length > 0) {
          const item = staged.value[0]
          await saveLocal(database, item.operation, item.draft)
          staged.value = staged.value.slice(1)
          cache.value = await readCache(database)
        }
      })
      storageError.value = ''
      committed = true
    } catch {
      storageError.value = 'Не удалось сохранить изменения на устройстве.'
    } finally {
      writing = false
    }
    if (committed && !conflict.value) void flush()
  }

  async function receive(state: StateResponse, batch: OutboxItem[] = []) {
    const { csrfToken, ...snapshot } = state
    api.setCSRF(csrfToken)
    if (!abort.signal.aborted) {
      await serialize(async database => {
        await saveRemote(database, snapshot, batch)
        cache.value = await readCache(database)
      })
    }
  }

  async function refreshIdentity() {
    const session = await api.me(abort.signal)
    verified = true
    if (!abort.signal.aborted) onSession(session)
  }

  function setRetry() {
    if (retry !== undefined || !navigator.onLine || abort.signal.aborted) return
    retry = window.setTimeout(() => {
      retry = undefined
      void flush()
    }, retryDelay)
    retryDelay = Math.min(retryDelay * 2, 60_000)
  }

  async function sendQueue(refresh: boolean) {
    await load()
    if (!verified) await refreshIdentity()
    let batch = batchOf(cache.value?.outbox ?? [])
    if (!batch.length && (refresh || !cache.value?.snapshot || connection.value === 'offline')) {
      await receive(await api.state(abort.signal))
    }
    let refreshed = false
    while (batch.length) {
      try {
        const result = await api.sync(batch.map(item => item.operation), abort.signal)
        if (result.appliedOpIds.length !== batch.length ||
            result.appliedOpIds.some((id, index) => id !== batch[index].operation.opId)) {
          throw new Error('Сервер не подтвердил изменения.')
        }
        await receive(result.state, batch)
      } catch (error) {
        if (!refreshed && error instanceof ApiError && error.status === 403) {
          refreshed = true
          await refreshIdentity()
          continue
        }
        if (error instanceof ApiError && [400, 404, 409, 413, 422].includes(error.status)) {
          conflict.value = { message: error.message, opId: error.operationId ?? batch[0].operation.opId }
          return
        }
        throw error
      }
      batch = batchOf(cache.value?.outbox ?? [])
      if (abort.signal.aborted) break
    }
  }

  function flush(refresh = false): Promise<void> {
    if (abort.signal.aborted || conflict.value) return Promise.resolve()
    if (!navigator.onLine) {
      connection.value = 'offline'
      return Promise.resolve()
    }
    if (inFlight) return inFlight
    window.clearTimeout(retry)
    retry = undefined
    const shouldRefresh = refresh || connection.value === 'offline'
    connection.value = 'syncing'
    const perform = () => sendQueue(shouldRefresh)
    inFlight = (navigator.locks
      ? navigator.locks.request('workout-sync-' + userId, { signal: abort.signal }, perform)
      : perform())
      .then(() => {
        connection.value = 'ready'
        retryDelay = 5_000
      })
      .catch(error => {
        if (abort.signal.aborted) return
        if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
          onExpired(error)
          return
        }
        connection.value = 'offline'
        setRetry()
      })
      .finally(() => {
        inFlight = null
        if (pending.value && connection.value === 'ready' && !writing && !storageError.value && !conflict.value) {
          void flush()
        }
      })
    return inFlight
  }

  function retrySync() {
    conflict.value = null
    if (staged.value.length) void persist()
    void flush(true)
  }

  async function discard() {
    const id = conflict.value?.opId
    if (!id) return
    try {
      await serialize(async database => {
        await discardOperation(database, id)
        cache.value = await readCache(database)
      })
      retrySync()
    } catch {
      storageError.value = 'Не удалось удалить изменение из очереди.'
    }
  }

  function close() {
    abort.abort()
    window.clearTimeout(retry)
    void local.then(() => db.then(database => database.close())).catch(() => {})
  }

  async function history(before: string) {
    try {
      return await api.history(before, abort.signal)
    } catch (error) {
      if (!abort.signal.aborted && error instanceof ApiError && (error.status === 401 || error.status === 403)) {
        onExpired(error)
      }
      throw error
    }
  }

  return {
    userId, view, timer, pending, storageError, conflict, connection, clock, load, stage, flush, retrySync, discard, close, history,
    logout: () => api.logout(abort.signal),
  }
}
