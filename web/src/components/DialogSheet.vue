<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'

const props = defineProps<{ open: boolean; title: string }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement | null>(null)
const titleId = useId()
let restoreFocus: HTMLElement | null = null

function close() {
  dialog.value?.close()
}

function update() {
  const element = dialog.value
  if (!element || props.open === element.open) return
  const back = window.Telegram?.WebApp?.initData ? window.Telegram.WebApp.BackButton : undefined
  if (props.open) {
    restoreFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    element.showModal()
    back?.onClick(close)
    back?.show()
  } else {
    close()
  }
}

function closed() {
  const back = window.Telegram?.WebApp?.initData ? window.Telegram.WebApp.BackButton : undefined
  back?.offClick(close)
  back?.hide()
  restoreFocus?.focus()
  restoreFocus = null
  if (props.open) emit('close')
}

onMounted(update)
watch(() => props.open, update, { flush: 'post' })
onBeforeUnmount(() => {
  if (dialog.value?.open) {
    close()
    closed()
  }
})
</script>

<template>
  <dialog ref="dialog" class="sheet" closedby="any" :aria-labelledby="titleId" @close="closed" @click.self="close">
    <div class="sheet-content">
      <header class="sheet-header">
        <h2 :id="titleId">{{ title }}</h2>
        <button type="button" class="icon-button" aria-label="Закрыть" @click="close">×</button>
      </header>
      <slot />
    </div>
  </dialog>
</template>
