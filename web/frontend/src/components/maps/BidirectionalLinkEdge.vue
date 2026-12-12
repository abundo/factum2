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

const fwd = computed(() => props.data?.live?.sourceToTarget || null)
const rev = computed(() => props.data?.live?.targetToSource || null)

const forwardStyle = computed(() => ({
  ...props.style,
  stroke: strokeFor(fwd.value),
  strokeWidth: 2.5,
  strokeDasharray: dashFor(fwd.value),
  opacity: opacityFor(fwd.value),
}))

const reverseStyle = computed(() => ({
  ...props.style,
  stroke: strokeFor(rev.value),
  strokeWidth: 2.5,
  strokeDasharray: dashFor(rev.value) || '4 3',
  opacity: opacityFor(rev.value),
}))

const label = computed(() => {
  const parts = []
  const a = formatSample(fwd.value, '→')
  const b = formatSample(rev.value, '←')
  if (a) parts.push(a)
  if (b) parts.push(b)
  if (parts.length) return parts.join(' · ')
  return props.data?.label || ''
})

function strokeFor(sample) {
  if (!sample) return '#94a3b8'
  if (sample.quality === 'error') return '#b91c1c'
  if (sample.quality === 'missing') return '#94a3b8'
  if (sample.quality === 'stale') return '#64748b'
  const pct = sample.utilization_pct
  if (pct == null || Number.isNaN(pct)) return '#16a34a'
  if (pct >= 90) return '#dc2626'
  if (pct >= 75) return '#ea580c'
  if (pct >= 50) return '#ca8a04'
  return '#16a34a'
}

function dashFor(sample) {
  if (!sample) return '2 4'
  if (sample.quality === 'missing' || sample.quality === 'stale') return '4 3'
  if (sample.quality === 'error') return '2 2'
  return undefined
}

function opacityFor(sample) {
  if (!sample) return 0.55
  if (sample.quality === 'error') return 0.95
  if (sample.quality === 'missing') return 0.55
  if (sample.quality === 'stale') return 0.7
  return 0.95
}

function formatSample(sample, arrow) {
  if (!sample) return ''
  if (sample.quality === 'error') return `${arrow} err`
  if (sample.quality === 'missing') return `${arrow} —`
  if (sample.utilization_pct != null && !Number.isNaN(sample.utilization_pct)) {
    const n = Math.round(sample.utilization_pct)
    const stale = sample.quality === 'stale' ? '?' : ''
    return `${arrow} ${n}%${stale}`
  }
  if (sample.value != null) {
    return `${arrow} ${formatBps(sample.value)}${sample.quality === 'stale' ? '?' : ''}`
  }
  return ''
}

function formatBps(v) {
  const n = Number(v)
  if (!Number.isFinite(n)) return '—'
  const abs = Math.abs(n)
  if (abs >= 1e9) return `${(n / 1e9).toFixed(1)}G`
  if (abs >= 1e6) return `${(n / 1e6).toFixed(1)}M`
  if (abs >= 1e3) return `${(n / 1e3).toFixed(0)}k`
  return `${n.toFixed(0)}`
}
</script>

<template>
  <g>
    <BaseEdge :id="`${id}-fwd`" :path="forwardPath" :marker-end="markerEnd" :style="forwardStyle" />
    <BaseEdge :id="`${id}-rev`" :path="reversePath" :style="reverseStyle" />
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
