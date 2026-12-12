<script setup>
import { Handle, Position } from '@vue-flow/core'

defineProps({
  data: {
    type: Object,
    required: true,
  },
})
</script>

<template>
  <div
    class="min-w-36 rounded border border-default bg-default px-3 py-2 text-sm shadow-sm"
  >
    <div class="font-medium truncate">{{ data.label || 'Device' }}</div>
    <div v-if="data.deviceId" class="text-xs text-muted">device {{ data.deviceId }}</div>
    <Handle id="out" type="source" :position="Position.Right" class="!bg-primary" />
    <Handle id="in" type="target" :position="Position.Left" class="!bg-primary" />
  </div>
</template>
