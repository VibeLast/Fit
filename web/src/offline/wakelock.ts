import { onScopeDispose, watch } from 'vue'

export function useWakeLock(active: () => boolean) {
  let lock: WakeLockSentinel | null = null
  let requesting = false
  let disposed = false

  async function update() {
    if (disposed || !active() || document.visibilityState !== 'visible') {
      const old = lock
      lock = null
      await old?.release().catch(() => {})
      return
    }
    if (!navigator.wakeLock || requesting || (lock && !lock.released)) return
    requesting = true
    try {
      const next = await navigator.wakeLock.request('screen')
      if (disposed || !active() || document.visibilityState !== 'visible') {
        await next.release()
      } else {
        lock = next
      }
    } catch {
      // Screen wake lock depends on device power and browser support.
    } finally {
      requesting = false
    }
  }

  const updateLock = () => void update()
  watch(active, updateLock, { immediate: true })
  document.addEventListener('visibilitychange', updateLock)
  onScopeDispose(() => {
    disposed = true
    document.removeEventListener('visibilitychange', updateLock)
    updateLock()
  })
}
