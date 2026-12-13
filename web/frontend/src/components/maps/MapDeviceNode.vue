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
</script>

<template>
  <div
    class="relative min-w-36 rounded border bg-default px-3 py-2 text-sm shadow-sm"
    :class="borderClass"
  >
    <!-- Compact connect points only — interface pick happens in the New link dialog. -->
    <Handle
      id="in"
      type="target"
      :position="Position.Left"
      :connectable="true"
      class="!bg-primary !w-2.5 !h-2.5 !border-2 !border-default"
    />
    <Handle
      id="out"
      type="source"
      :position="Position.Right"
      :connectable="true"
      class="!bg-primary !w-2.5 !h-2.5 !border-2 !border-default"
    />
    <div class="whitespace-nowrap font-medium truncate max-w-48">
      {{ data.label || 'Device' }}
    </div>
    <div v-if="badge.text" class="text-[11px] mt-0.5" :class="badge.className">{{ badge.text }}</div>
    <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>
  </div>
</template>
