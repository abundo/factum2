<script setup>
import { computed, inject } from 'vue'
import {
  BaseEdge,
  EdgeLabelRenderer,
  getBezierPath,
  getSimpleBezierPath,
  getSmoothStepPath,
  getStraightPath,
} from '@vue-flow/core'

const props = defineProps({
  id: { type: String, required: true },
  sourceX: { type: Number, required: true },
  sourceY: { type: Number, required: true },
  targetX: { type: Number, required: true },
  targetY: { type: Number, required: true },
  sourcePosition: { type: String, required: true },
  targetPosition: { type: String, required: true },
  selected: { type: Boolean, default: false },
  sourceNode: { type: Object, default: null },
  targetNode: { type: Object, default: null },
  sourceHandleId: { type: String, default: null },
  targetHandleId: { type: String, default: null },
  data: { type: Object, default: () => ({}) },
  markerEnd: { type: String, default: undefined },
  style: { type: Object, default: undefined },
})

const editor = inject('mapEditor', null)

function nodeCenter(node) {
  if (!node) return null
  const w = node.dimensions?.width || node.width || 160
  const h = node.dimensions?.height || node.height || 72
  const x = node.computedPosition?.x ?? node.position?.x ?? 0
  const y = node.computedPosition?.y ?? node.position?.y ?? 0
  return { x: x + w / 2, y: y + h / 2 }
}

function isBodyHandle(id) {
  return id === 'body'
}

const dragPreview = computed(() => {
  // Prefer the provided ref so Vue tracks pointer moves.
  const d = editor?.edgeEndDrag?.value ?? editor?.getEdgeEndDrag?.()
  if (!d || d.edgeId !== props.id) return null
  return d
})

const endpoints = computed(() => {
  let sourceX = props.sourceX
  let sourceY = props.sourceY
  let targetX = props.targetX
  let targetY = props.targetY
  if (isBodyHandle(props.sourceHandleId) || props.data?.attachSource === 'center') {
    const c = nodeCenter(props.sourceNode)
    if (c) {
      sourceX = c.x
      sourceY = c.y
    }
  }
  if (isBodyHandle(props.targetHandleId) || props.data?.attachTarget === 'center') {
    const c = nodeCenter(props.targetNode)
    if (c) {
      targetX = c.x
      targetY = c.y
    }
  }
  const drag = dragPreview.value
  if (drag) {
    if (drag.which === 'source') {
      sourceX = drag.x
      sourceY = drag.y
    } else if (drag.which === 'target') {
      targetX = drag.x
      targetY = drag.y
    }
  }
  return { sourceX, sourceY, targetX, targetY }
})

function normalizePathType(raw) {
  const t = (raw || '').toLowerCase()
  if (t === 'default' || t === 'bezier' || t === '') return 'bezier'
  if (t === 'simplebezier' || t === 'simple-bezier') return 'simplebezier'
  if (t === 'straight' || t === 'step' || t === 'smoothstep') return t
  return 'bezier'
}

const path = computed(() => {
  const { sourceX, sourceY, targetX, targetY } = endpoints.value
  const base = {
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition: props.sourcePosition,
    targetPosition: props.targetPosition,
  }
  // Live drag always follows the pointer with a straight rubber band.
  if (dragPreview.value) {
    return getStraightPath({ sourceX, sourceY, targetX, targetY })
  }
  const bothBody =
    (isBodyHandle(props.sourceHandleId) || props.data?.attachSource === 'center') &&
    (isBodyHandle(props.targetHandleId) || props.data?.attachTarget === 'center')
  // Explicit pathType wins; otherwise keep prior center→straight / else bezier default.
  const explicit = (props.data?.pathType || '').trim()
  const pathType = explicit
    ? normalizePathType(explicit)
    : bothBody || props.data?.attach === 'center'
      ? 'straight'
      : 'bezier'
  switch (pathType) {
    case 'straight':
      return getStraightPath({ sourceX, sourceY, targetX, targetY })
    case 'simplebezier':
      return getSimpleBezierPath(base)
    case 'step':
      return getSmoothStepPath({ ...base, borderRadius: 0 })
    case 'smoothstep':
      return getSmoothStepPath(base)
    case 'bezier':
    default:
      return getBezierPath(base)
  }
})

const edgePath = computed(() => path.value[0])
const labelX = computed(() => path.value[1])
const labelY = computed(() => path.value[2])

const fwd = computed(() => props.data?.live?.sourceToTarget || null)
const rev = computed(() => props.data?.live?.targetToSource || null)
const editing = computed(() => !!props.data?.editing || !!editor?.isEditing?.())
const showEndGrips = computed(() => props.selected && editing.value && !dragPreview.value)

const strokeColor = computed(() => {
  if (props.data?.strokeColor) return props.data.strokeColor
  return strokeFor(worseSample(fwd.value, rev.value))
})

const lineStyle = computed(() => {
  const sample = worseSample(fwd.value, rev.value)
  const dotted = props.data?.strokeStyle === 'dotted'
  return {
    ...props.style,
    stroke: strokeColor.value,
    strokeWidth: props.selected || dragPreview.value ? 3.5 : 2.5,
    strokeDasharray: dotted ? '5 4' : dashFor(sample),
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

const labelStyle = computed(() => {
  const style = {
    position: 'absolute',
    transform: `translate(-50%, -50%) translate(${labelX.value}px, ${labelY.value}px)`,
  }
  const fam = (props.data?.fontFamily || '').trim()
  if (fam) style.fontFamily = fam
  const size = Number(props.data?.fontSize)
  if (Number.isFinite(size) && size > 0) style.fontSize = `${size}px`
  if (props.data?.fontBold) style.fontWeight = '700'
  if (props.data?.fontItalic) style.fontStyle = 'italic'
  const fc = (props.data?.fontColor || '').trim()
  if (fc) style.color = fc
  const bg = (props.data?.textBgColor || '').trim()
  if (bg) style.backgroundColor = bg
  return style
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

function onEndPointerDown(which, ev) {
  editor?.startEdgeEndDrag?.(props.id, which, ev)
}
</script>

<template>
  <g>
    <BaseEdge :id="id" :path="edgePath" :marker-end="markerEnd" :style="lineStyle" />
    <EdgeLabelRenderer>
      <div
        v-if="label"
        class="nodrag nopan pointer-events-none rounded bg-default/90 px-1 text-xs text-muted"
        :style="labelStyle"
      >
        {{ label }}
      </div>
      <div
        v-if="showEndGrips"
        class="nodrag nopan map-edge-end-grip"
        title="Drag to reattach this end"
        :style="{
          position: 'absolute',
          transform: `translate(-50%, -50%) translate(${endpoints.sourceX}px, ${endpoints.sourceY}px)`,
          zIndex: 1002,
        }"
        @pointerdown.stop.prevent="onEndPointerDown('source', $event)"
      />
      <div
        v-if="showEndGrips"
        class="nodrag nopan map-edge-end-grip"
        title="Drag to reattach this end"
        :style="{
          position: 'absolute',
          transform: `translate(-50%, -50%) translate(${endpoints.targetX}px, ${endpoints.targetY}px)`,
          zIndex: 1002,
        }"
        @pointerdown.stop.prevent="onEndPointerDown('target', $event)"
      />
      <!-- Floating grip follows pointer while dragging. -->
      <div
        v-if="dragPreview"
        class="nodrag nopan map-edge-end-grip map-edge-end-grip--dragging"
        :style="{
          position: 'absolute',
          transform: `translate(-50%, -50%) translate(${dragPreview.x}px, ${dragPreview.y}px)`,
          zIndex: 1003,
        }"
      />
    </EdgeLabelRenderer>
  </g>
</template>

<style scoped>
.map-edge-end-grip {
  width: 14px;
  height: 14px;
  border-radius: 9999px;
  background: var(--ui-primary);
  border: 2px solid var(--ui-bg, #fff);
  box-shadow: 0 0 0 1px color-mix(in oklab, var(--ui-primary) 40%, transparent);
  cursor: grab;
  pointer-events: all;
}
.map-edge-end-grip:active,
.map-edge-end-grip--dragging {
  cursor: grabbing;
  pointer-events: none;
}
</style>
