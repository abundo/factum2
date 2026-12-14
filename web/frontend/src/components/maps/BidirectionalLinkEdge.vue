<script setup>
import { computed } from 'vue'
import { BaseEdge, EdgeLabelRenderer, getBezierPath, getStraightPath } from '@vue-flow/core'

const props = defineProps({
  id: { type: String, required: true },
  sourceX: { type: Number, required: true },
  sourceY: { type: Number, required: true },
  targetX: { type: Number, required: true },
  targetY: { type: Number, required: true },
  sourcePosition: { type: String, required: true },
  targetPosition: { type: String, required: true },
  selected: { type: Boolean, default: false },
  data: { type: Object, default: () => ({}) },
  markerEnd: { type: String, default: undefined },
  style: { type: Object, default: undefined },
})

const path = computed(() => {
  // Center-disc links: straight center-to-center. Edge-dot links: bezier by side.
  if (props.data?.attach === 'center') {
    return getStraightPath({
      sourceX: props.sourceX,
      sourceY: props.sourceY,
      targetX: props.targetX,
      targetY: props.targetY,
    })
  }
  return getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    targetX: props.targetX,
    targetY: props.targetY,
    sourcePosition: props.sourcePosition,
    targetPosition: props.targetPosition,
  })
})

const edgePath = computed(() => path.value[0])
const labelX = computed(() => path.value[1])
const labelY = computed(() => path.value[2])

const fwd = computed(() => props.data?.live?.sourceToTarget || null)
const rev = computed(() => props.data?.live?.targetToSource || null)

// One stroke for editor presentation; live color prefers the busier direction.
const lineStyle = computed(() => {
  const sample = worseSample(fwd.value, rev.value)
  return {
    ...props.style,
    stroke: strokeFor(sample),
    strokeWidth: props.selected ? 3.5 : 2.5,
    strokeDasharray: dashFor(sample),
    opacity: opacityFor(sample),
  }
})

const label = computed(() => {
  const parts = []
  const a = formatSample(fwd.value, '→')
  const b = formatSample(rev.value, '←')
  if (a) parts.push(a)
  if (b) parts.push(b)
  if (parts.length) return parts.join(' · ')
  return props.data?.label || ''
})

function worseSample(a, b) {
  if (!a) return b
  if (!b) return a
  const pa = a.utilization_pct
  const pb = b.utilization_pct
  if (pa != null && pb != null) return pa >= pb ? a : b
  return a
}

function strokeFor(sample) {
  if (!sample) return 'var(--ui-primary, #6366f1)'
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
  if (!sample) return undefined
  if (sample.quality === 'missing' || sample.quality === 'stale') return '4 3'
  if (sample.quality === 'error') return '2 2'
  return undefined
}

function opacityFor(sample) {
  if (!sample) return 0.9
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
    <BaseEdge :id="id" :path="edgePath" :marker-end="markerEnd" :style="lineStyle" />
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
