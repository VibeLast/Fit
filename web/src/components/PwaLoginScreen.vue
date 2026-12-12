<script setup lang="ts">
import { ref } from 'vue'
import { ApiError, WorkoutAPI } from '../api/client'
import type { Session } from '../domain/types'

defineProps<{ message: string }>()
const emit = defineEmits<{ login: [session: Session] }>()
const code = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  if (!/^\d{6}$/.test(code.value) || busy.value) return
  busy.value = true
  error.value = ''
  try {
    emit('login', await new WorkoutAPI().login(code.value))
  } catch (reason) {
    error.value = reason instanceof ApiError ? reason.message : 'Связь с сервером недоступна. Проверьте подключение.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="entry">
    <section class="entry-card">
      <img class="entry-icon" src="/icons/fit-192.png" width="72" height="72" alt="">
      <h1>Тренировки</h1>
      <p>Отправьте боту команду <code>/pwa</code> и введите полученный 6-значный код.</p>
      <form class="stack" @submit.prevent="submit">
        <label class="field">
          <span>Код входа</span>
          <input v-model.trim="code" class="code-field" type="text" inputmode="numeric" name="code"
                 autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" placeholder="000000" required>
        </label>
        <p v-if="error || message" class="form-message" role="status">{{ error || message }}</p>
        <button class="button primary wide" :disabled="busy || !/^\d{6}$/.test(code)">
          {{ busy ? 'Вход…' : 'Войти' }}
        </button>
      </form>
    </section>
  </main>
</template>
