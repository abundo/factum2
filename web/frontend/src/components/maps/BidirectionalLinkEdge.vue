<script setup>
import { computed } from 'vue'
import { BaseEdge, EdgeLabelRenderer, getBezierPath } from '@vue-flow/core'

const props = defineProps({
  id: { type: String, required: true },
  sourceX: { type: Number, required: true },
  sourceY: { type: Number, required: true },
  targetX: { type: Number, required: true },
  targetY: { type: Number, required: true },
  sourcePosition: { type: String, required: true },
  targetPosition: { type: String, required: true },
  data: { type: Object, default: () => ({}) },
  markerEnd: { type: String, default: undefined },
  style: { type: Object, default: undefined },
})

const path = computed(() =>
  getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    targetX: props.targetX,
    targetY: props.targetY,
    sourcePosition: props.sourcePosition,
    targetPosition: props.targetPosition,
  }),
)

const forwardPath = computed(() => path.value[0])
const labelX = computed(() => path.value[1])
const labelY = computed(() => path.value[2])

// Offset second stroke so TX/RX directions stay visually distinct.
const reversePath = computed(() =>
  getBezierPath({
    sourceX: props.targetX,
    sourceY: props.targetY + 6,
    targetX: props.sourceX,
    targetY: props.sourceY + 6,
    sourcePosition: props.targetPosition,
    targetPosition: props.sourcePosition,
  })[0],
)

const label = computed(() => props.data?.label || '')
</script>

<template>
  <g>
    <BaseEdge :id="`${id}-fwd`" :path="forwardPath" :marker-end="markerEnd" :style="style" />
    <BaseEdge
      :id="`${id}-rev`"
      :path="reversePath"
      :style="{ ...(style || {}), strokeDasharray: '4 3', opacity: 0.85 }"
    />
    <EdgeLabelRenderer>
      <div
        v-if="label"
        class="nodrag nopan pointer-events-none rounded bg-default/90 px-1 text-xs text-muted"
        :style="{
          position: 'absolute',
          transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`,
        }"
      >
        {{ label }}
      </div>
    </EdgeLabelRenderer>
  </g>
</template>
