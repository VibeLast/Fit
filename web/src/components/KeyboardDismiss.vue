<script setup lang="ts">
import { onMounted, onUnmounted, ref, shallowRef } from 'vue'

const host = shallowRef<HTMLElement | null>(null)
const inset = ref(0)
const viewport = window.visualViewport

function update() {
  const field = document.activeElement
  const isTextField = field instanceof HTMLInputElement &&
    ['text', 'search', 'number', 'tel', 'url', 'email', 'password'].includes(field.type)
  if (isTextField && !field.readOnly && !field.disabled) {
    host.value = field.closest<HTMLDialogElement>('dialog[open]') ?? document.body
  } else {
    host.value = null
  }
  inset.value = viewport ? Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop) : 0
}

const focusChanged = () => queueMicrotask(update)

function dismiss() {
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
}

onMounted(() => {
  document.addEventListener('focusin', focusChanged)
  document.addEventListener('focusout', focusChanged)
  viewport?.addEventListener('resize', update)
  viewport?.addEventListener('scroll', update)
})

onUnmounted(() => {
  document.removeEventListener('focusin', focusChanged)
  document.removeEventListener('focusout', focusChanged)
  viewport?.removeEventListener('resize', update)
  viewport?.removeEventListener('scroll', update)
})
</script>

<template>
  <Teleport v-if="host" :to="host">
    <button class="button keyboard-dismiss" type="button" :style="{ '--keyboard-inset': inset + 'px' }"
            @pointerdown.prevent @click="dismiss">Скрыть клавиатуру</button>
  </Teleport>
</template>
