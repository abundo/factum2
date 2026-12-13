<script setup>
import { computed } from 'vue'
import { Handle, Position } from '@vue-flow/core'

const props = defineProps({
  data: {
    type: Object,
    required: true,
  },
})

const status = computed(() => props.data?.live?.status || null)
const libre = computed(() => props.data?.live?.librenms || null)

const badge = computed(() => {
  const s = status.value
  if (!s) return { text: '', className: 'text-muted' }
  if (s.quality === 'error') return { text: 'provider error', className: 'text-error' }
  if (s.quality === 'missing') return { text: 'no status', className: 'text-muted' }
  if (s.quality === 'stale') return { text: `${s.state} (stale)`, className: 'text-warning' }
  if (s.state === 'ok' || s.state === 'up') return { text: s.state, className: 'text-success' }
  if (s.state === 'down' || s.state === 'critical' || s.state === 'unreachable') {
    return { text: s.state, className: 'text-error' }
  }
  return { text: s.state || 'unknown', className: 'text-muted' }
})

const borderClass = computed(() => {
  const s = status.value
  if (!s) return 'border-default'
  if (s.quality === 'error') return 'border-error'
  if (s.quality === 'missing' || s.quality === 'stale') return 'border-muted'
  if (s.state === 'down' || s.state === 'critical' || s.state === 'unreachable') return 'border-error'
  if (s.state === 'ok' || s.state === 'up') return 'border-success'
  return 'border-default'
})

const sideHandleClass =
  '!bg-primary !w-2.5 !h-2.5 !border-2 !border-default !z-20'
</script>

<template>
  <!--
    Root cause of the move regression: a full-card invisible Handle +
    dragHandle=".map-device-drag" meant almost every pointerdown started a
    connection, and the tiny grip was hard to hit. Card is freely
    draggable again; connect from center disc or edge dots.
  -->
  <div
    class="relative min-w-36 min-h-[4.5rem] rounded border bg-default px-3 py-2 text-sm shadow-sm cursor-grab active:cursor-grabbing"
    :class="borderClass"
  >
    <Handle
      id="left"
      type="source"
      :position="Position.Left"
      :connectable="true"
      :class="sideHandleClass"
    />
    <Handle
      id="right"
      type="source"
      :position="Position.Right"
      :connectable="true"
      :class="sideHandleClass"
    />
    <Handle
      id="top"
      type="source"
      :position="Position.Top"
      :connectable="true"
      :class="sideHandleClass"
    />
    <Handle
      id="bottom"
      type="source"
      :position="Position.Bottom"
      :connectable="true"
      :class="sideHandleClass"
    />

    <!-- Middle/body connect disc (center-to-center links stay on this handle). -->
    <Handle
      id="body"
      type="source"
      :position="Position.Top"
      :connectable="true"
      class="!left-1/2 !top-1/2 !bottom-auto !right-auto !-translate-x-1/2 !-translate-y-1/2 !w-8 !h-8 !rounded-full !border-2 !border-primary/50 !bg-primary/20 !z-30"
      title="Drag to connect"
    />

    <div class="relative z-0 pr-1">
      <div class="whitespace-nowrap font-medium truncate max-w-48">
        {{ data.label || 'Device' }}
      </div>
      <div v-if="badge.text" class="text-[11px] mt-0.5" :class="badge.className">
        {{ badge.text }}
      </div>
      <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>
    </div>
  </div>
</template>
