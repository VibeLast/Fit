import { isState } from '../api/guards'
import { applyChange, normalizeWorkout } from '../domain/calc'
import type { Operation, OutboxItem, RestTimer, State, Workout } from '../domain/types'

interface LocalDraft {
  workout: Workout | null
  timer: RestTimer | null
}

export interface Cache {
  snapshot: State | null
  draft: LocalDraft | null
  outbox: OutboxItem[]
}

const stores = ['snapshot', 'activeWorkout', 'outbox']
const key = 'current'

function request<T>(value: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    value.onsuccess = () => resolve(value.result)
    value.onerror = () => reject(value.error)
  })
}

function done(transaction: IDBTransaction) {
  const completion = new Promise<void>((resolve, reject) => {
    transaction.oncomplete = () => resolve()
    transaction.onabort = () => reject(transaction.error ?? new Error('Запись прервана'))
  })
  void completion.catch(() => {})
  return completion
}

export function openDB(userId: string) {
  const open = indexedDB.open('workout-db-' + userId, 1)
  open.onupgradeneeded = () => {
    const db = open.result
    db.createObjectStore('snapshot')
    db.createObjectStore('activeWorkout')
    db.createObjectStore('outbox', { keyPath: 'seq', autoIncrement: true })
  }
  return request(open)
}

export async function readCache(db: IDBDatabase): Promise<Cache> {
  const tx = db.transaction(stores)
  const complete = done(tx)
  const [snapshot, draft, outbox] = await Promise.all([
    request<unknown>(tx.objectStore('snapshot').get(key)),
    request<LocalDraft | undefined>(tx.objectStore('activeWorkout').get(key)),
    request<OutboxItem[]>(tx.objectStore('outbox').getAll()),
  ])
  await complete
  return { snapshot: isState(snapshot) ? snapshot : null, draft: draft ?? null, outbox }
}

export async function saveLocal(db: IDBDatabase, operation: Operation | null, draft: LocalDraft) {
  const tx = db.transaction(['activeWorkout', 'outbox'], 'readwrite')
  const complete = done(tx)
  // Form data can contain Vue proxies, so store the same JSON representation sent to the API.
  tx.objectStore('activeWorkout').put(JSON.parse(JSON.stringify(draft)), key)
  if (operation) {
    tx.objectStore('outbox').add({ operation: JSON.parse(JSON.stringify(operation)), createdAt: new Date().toISOString() })
  }
  await complete
}

export function project(snapshot: State, outbox: OutboxItem[]) {
  const state = {
    ...snapshot,
    activeWorkout: snapshot.activeWorkout ? normalizeWorkout(snapshot.activeWorkout) : null,
    workouts: snapshot.workouts.map(normalizeWorkout),
  }
  return outbox.reduce((current, item) => applyChange(current, item.operation), state)
}

export async function saveRemote(db: IDBDatabase, snapshot: State, acknowledged: OutboxItem[] = []) {
  const tx = db.transaction(stores, 'readwrite')
  const complete = done(tx)
  const queue = tx.objectStore('outbox')
  const active = tx.objectStore('activeWorkout')
  const [outbox, draft] = await Promise.all([
    request<OutboxItem[]>(queue.getAll()),
    request<LocalDraft | undefined>(active.get(key)),
  ])
  const removed = new Set(acknowledged.map(item => item.seq))
  // A second tab may already have committed this response and moved on to a newer batch.
  if (acknowledged.every(item => outbox.some(pending => pending.seq === item.seq))) {
    for (const item of acknowledged) queue.delete(item.seq)
    const remaining = outbox.filter(item => !removed.has(item.seq))
    const workout = project(snapshot, remaining).activeWorkout
    const timer = workout && draft?.workout?.id === workout.id ? draft.timer : null
    active.put({ workout, timer }, key)
    tx.objectStore('snapshot').put(snapshot, key)
  }
  await complete
}

export async function discardOperation(db: IDBDatabase, opId: string) {
  const tx = db.transaction(stores, 'readwrite')
  const complete = done(tx)
  const queue = tx.objectStore('outbox')
  const active = tx.objectStore('activeWorkout')
  const [snapshot, draft, outbox] = await Promise.all([
    request<State | undefined>(tx.objectStore('snapshot').get(key)),
    request<LocalDraft | undefined>(active.get(key)),
    request<OutboxItem[]>(queue.getAll()),
  ])
  const item = outbox.find(item => item.operation.opId === opId)
  if (item) {
    queue.delete(item.seq)
    const workout = snapshot ? project(snapshot, outbox.filter(entry => entry !== item)).activeWorkout : null
    active.put({ workout, timer: workout && draft?.workout?.id === workout.id ? draft.timer : null }, key)
  }
  await complete
}
