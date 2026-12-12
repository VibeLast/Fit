<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'

const props = defineProps<{ open: boolean; title: string; swipeToClose?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement | null>(null)
const titleId = useId()
let restoreFocus: HTMLElement | null = null

let swipe: { x: number; y: number; distance: number } | null = null

function resetSwipe() {
  swipe = null
  dialog.value?.classList.remove('dragging')
  dialog.value?.style.removeProperty('transform')
}

function startSwipe(event: TouchEvent) {
  resetSwipe()
  const panel = dialog.value
  const target = event.target
  if (!panel || !props.swipeToClose || !matchMedia('(max-width: 599px)').matches ||
      event.touches.length !== 1 || panel.scrollTop > 0 || panel.classList.contains('closing') ||
      !(target instanceof Element) || target === panel || target.closest('input, textarea, select, label') ||
      (target.closest('.picker-list')?.scrollTop ?? 0) > 0) return
  const touch = event.touches[0]
  swipe = { x: touch.clientX, y: touch.clientY, distance: 0 }
}

function moveSwipe(event: TouchEvent) {
  const panel = dialog.value
  if (!swipe || !panel) return
  if (!event.cancelable || event.touches.length !== 1 || !props.swipeToClose) return resetSwipe()
  const touch = event.touches[0]
  const distance = touch.clientY - swipe.y
  if (!panel.classList.contains('dragging')) {
    const horizontal = Math.abs(touch.clientX - swipe.x)
    if (Math.max(Math.abs(distance), horizontal) < 8) return
    if (distance <= horizontal || panel.scrollTop > 0) return resetSwipe()
    panel.classList.add('dragging')
  }
  event.preventDefault()
  swipe.distance = Math.max(0, distance)
  panel.style.transform = `translateY(${swipe.distance}px)`
}

function finishSwipe() {
  if (swipe && swipe.distance >= 72) close()
  else resetSwipe()
}

async function close() {
  const panel = dialog.value
  if (!panel?.open || panel.classList.contains('closing')) return
  panel.classList.add('closing')
  resetSwipe()
  // Keep the slot mounted until the panel has left the screen.
  await Promise.allSettled(panel.getAnimations().map(animation => animation.finished))
  if (panel.classList.contains('closing')) panel.close()
}

function update() {
  const element = dialog.value
  if (!element || props.open === element.open) return
  const back = window.Telegram?.WebApp?.initData ? window.Telegram.WebApp.BackButton : undefined
  if (props.open) {
    element.classList.remove('closing')
    restoreFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    element.showModal()
    element.scrollTop = 0
    back?.onClick(close)
    back?.show()
  } else {
    resetSwipe()
    element.close()
  }
}

function closed() {
  if (dialog.value?.open) return
  const back = window.Telegram?.WebApp?.initData ? window.Telegram.WebApp.BackButton : undefined
  back?.offClick(close)
  back?.hide()
  restoreFocus?.focus({ preventScroll: true })
  restoreFocus = null
  if (props.open) emit('close')
}

onMounted(update)
watch(() => props.open, update, { flush: 'post' })
onBeforeUnmount(() => {
  if (dialog.value?.open) {
    dialog.value.close()
    closed()
  }
})
</script>

<template>
  <dialog ref="dialog" class="sheet" :aria-labelledby="titleId" @close="closed" @cancel.prevent="close" @click.self="close"
          @touchstart.passive="startSwipe" @touchmove="moveSwipe" @touchend="finishSwipe" @touchcancel="resetSwipe">
    <div class="sheet-content">
      <div v-if="swipeToClose" class="sheet-handle" aria-hidden="true"></div>
      <header class="sheet-header">
        <h2 :id="titleId">{{ title }}</h2>
        <button type="button" class="icon-button" aria-label="Закрыть" @click="close">×</button>
      </header>
      <slot />
    </div>
  </dialog>
</template>
