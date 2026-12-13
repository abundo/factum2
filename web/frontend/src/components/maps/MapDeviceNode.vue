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
  <div
    class="relative min-w-36 rounded border bg-default px-2 py-2 text-sm shadow-sm"
    :class="borderClass"
  >
    <!-- Body connect surface (drag the grip to move the node). -->
    <Handle
      id="body"
      type="source"
      :position="Position.Top"
      :connectable="true"
      class="!absolute !inset-0 !translate-x-0 !translate-y-0 !left-0 !top-0 !w-full !h-full !rounded !border-0 !bg-transparent !opacity-0 !z-10"
    />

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

    <div class="relative z-[15] flex items-start gap-1">
      <div
        class="map-device-drag mt-0.5 inline-flex size-5 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted hover:bg-elevated"
        title="Drag to move"
      >
        <UIcon name="i-lucide-grip-vertical" class="size-4" />
      </div>
      <div class="min-w-0 pointer-events-none">
        <div class="whitespace-nowrap font-medium truncate max-w-44">
          {{ data.label || 'Device' }}
        </div>
        <div v-if="badge.text" class="text-[11px] mt-0.5" :class="badge.className">
          {{ badge.text }}
        </div>
        <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>
      </div>
    </div>
  </div>
</template>
