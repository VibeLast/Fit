import { isHistory, isLogout, isSession, isStateResponse, isSync, object } from './guards'
import type { Operation, Session } from '../domain/types'

export class ApiError extends Error {
  constructor(readonly status: number, message: string, readonly operationId?: string) {
    super(message)
  }
}

export class WorkoutAPI {
  private csrf: string | null = null

  constructor(private readonly initData = '', private readonly userId?: string) {}

  setCSRF(token: string | null) {
    this.csrf = token
  }

  private async request<T>(
    path: string, guard: (data: unknown) => data is T, signal?: AbortSignal, payload?: object, post = false,
  ): Promise<T> {
    const headers = new Headers({ Accept: 'application/json' })
    if (this.initData) headers.set('Authorization', 'tma ' + this.initData)
    if (this.userId) headers.set('X-Workout-User-ID', this.userId)
    if (payload) headers.set('Content-Type', 'application/json')
    if (this.csrf && post && !this.initData) headers.set('X-CSRF-Token', this.csrf)

    const controller = new AbortController()
    const abort = () => controller.abort()
    if (signal?.aborted) abort()
    signal?.addEventListener('abort', abort, { once: true })
    const timeout = window.setTimeout(abort, 20_000)
    try {
      const response = await fetch('/api' + path, {
        method: post ? 'POST' : 'GET',
        credentials: this.initData ? 'omit' : 'same-origin',
        cache: 'no-store', signal: controller.signal, headers,
        body: payload ? JSON.stringify(payload) : undefined,
      })
      const result: unknown = await response.json().catch(() => null)
      if (!response.ok) {
        const error = object(result) && object(result.error) ? result.error : null
        const message = error && typeof error.message === 'string' ? error.message : 'Сервер не принял запрос.'
        const operationId = error && object(error.fields) && typeof error.fields.operation === 'string'
          ? error.fields.operation : undefined
        throw new ApiError(response.status, message, operationId)
      }
      if (!object(result) || !guard(result.data)) throw new Error('Сервер вернул неизвестный формат данных.')
      return result.data
    } finally {
      window.clearTimeout(timeout)
      signal?.removeEventListener('abort', abort)
    }
  }

  async me(signal?: AbortSignal): Promise<Session> {
    const session = await this.request('/auth/me', isSession, signal)
    this.setCSRF(session.csrfToken)
    return session
  }

  login(code: string) {
    return this.request('/auth/pwa-login', isSession, undefined, { code }, true)
  }

  logout(signal?: AbortSignal) {
    return this.request('/auth/logout', isLogout, signal, undefined, true)
  }

  state(signal?: AbortSignal) {
    return this.request('/state', isStateResponse, signal)
  }

  history(before: string, signal?: AbortSignal) {
    return this.request('/history?' + new URLSearchParams({ before }), isHistory, signal)
  }

  sync(operations: Operation[], signal?: AbortSignal) {
    return this.request('/sync', isSync, signal, { operations }, true)
  }
}
