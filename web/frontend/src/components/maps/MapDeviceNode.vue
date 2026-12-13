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
const ifaces = computed(() => props.data?.interfaces || [])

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
    class="w-max min-w-40 rounded border bg-default px-2 py-1 shadow-sm"
    :class="borderClass"
  >
    <div class="whitespace-nowrap text-sm font-medium truncate max-w-56">
      {{ data.label || 'Device' }}
    </div>
    <div v-if="data.deviceId" class="text-[11px] text-muted">device {{ data.deviceId }}</div>
    <div v-if="badge.text" class="text-[11px]" :class="badge.className">{{ badge.text }}</div>
    <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>

    <div v-if="ifaces.length" class="mt-1 flex flex-col">
      <div
        v-for="iface in ifaces"
        :key="iface.id"
        class="relative flex h-4 items-center text-[11px] leading-none text-muted"
      >
        <Handle
          :id="`in-${iface.id}`"
          type="target"
          :position="Position.Left"
          :connectable="true"
          class="!bg-primary !w-2.5 !h-2.5"
        />
        <span class="whitespace-nowrap px-1">{{ iface.name }}</span>
        <Handle
          :id="String(iface.id)"
          type="source"
          :position="Position.Right"
          :connectable="true"
          class="!bg-primary !w-2.5 !h-2.5"
        />
      </div>
    </div>
    <template v-else>
      <Handle id="out" type="source" :position="Position.Right" class="!bg-primary" />
      <Handle id="in" type="target" :position="Position.Left" class="!bg-primary" />
      <div class="text-[11px] text-muted">No interfaces loaded</div>
    </template>
  </div>
</template>
