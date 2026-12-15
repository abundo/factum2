<script setup>
import { computed, inject } from 'vue'
import { useNodeId } from '@vue-flow/core'

const props = defineProps({
  data: {
    type: Object,
    required: true,
  },
})

const nodeId = useNodeId()
const editor = inject('mapEditor', null)

const editing = computed(() => !!props.data?.editing)
const selected = computed(() => !!props.data?.selected)
const shape = computed(() => {
  const s = (props.data?.shape || 'rectangle').toLowerCase()
  if (['rectangle', 'square', 'rounded', 'circle', 'ellipse', 'diamond'].includes(s)) return s
  return 'rectangle'
})
const width = computed(() => Math.max(40, Number(props.data?.width) || 240))
const height = computed(() => Math.max(40, Number(props.data?.height) || 160))

const fillColor = computed(() => {
  const c = (props.data?.fillColor || '').trim()
  return c || '#94a3b8'
})
const strokeColor = computed(() => {
  const c = (props.data?.strokeColor || '').trim()
  return c || '#64748b'
})
const fillOpacity = computed(() => {
  const raw = props.data?.fillOpacity
  if (raw === 0 || raw === '0') return 0
  const o = Number(raw)
  if (Number.isFinite(o)) return Math.min(1, Math.max(0, o))
  return 0.25
})
const strokeWidth = computed(() => {
  const w = Number(props.data?.strokeWidth)
  if (Number.isFinite(w) && w > 0) return Math.min(24, Math.max(1, w))
  return 2
})
const dotted = computed(() => props.data?.strokeStyle === 'dotted')

const labelStyle = computed(() => {
  const style = {}
  const fam = (props.data?.fontFamily || '').trim()
  if (fam) style.fontFamily = fam
  const size = Number(props.data?.fontSize)
  if (Number.isFinite(size) && size > 0) style.fontSize = `${size}px`
  if (props.data?.fontBold) style.fontWeight = '700'
  else style.fontWeight = '600'
  if (props.data?.fontItalic) style.fontStyle = 'italic'
  const fc = (props.data?.fontColor || '').trim()
  if (fc) style.color = fc
  else style.color = strokeColor.value
  const bg = (props.data?.textBgColor || '').trim()
  if (bg) {
    style.backgroundColor = bg
    style.borderRadius = '2px'
    style.padding = '0 4px'
  }
  return style
})

const boxStyle = computed(() => ({
  width: `${width.value}px`,
  height: `${height.value}px`,
}))

const diamondPoints = computed(() => {
  const w = width.value
  const h = height.value
  const pad = strokeWidth.value
  return `${w / 2},${pad} ${w - pad},${h / 2} ${w / 2},${h - pad} ${pad},${h / 2}`
})

/** Wide invisible stroke so the border is easy to grab without covering device centers. */
const hitStrokeWidth = computed(() => Math.max(16, strokeWidth.value + 12))

const shapeGeom = computed(() => {
  const sw = strokeWidth.value
  const w = width.value
  const h = height.value
  return {
    x: sw / 2,
    y: sw / 2,
    w: w - sw,
    h: h - sw,
    cx: w / 2,
    cy: h / 2,
    rx: (w - sw) / 2,
    ry: (h - sw) / 2,
  }
})

function patch(dataPatch, stylePatch = null, positionPatch = null) {
  editor?.patchNode?.(nodeId, dataPatch, stylePatch, positionPatch)
}

/** edge: n|s|e|w|ne|nw|se|sw */
function startResize(edge, ev) {
  if (!editing.value) return
  ev.stopPropagation()
  ev.preventDefault()
  const startX = ev.clientX
  const startY = ev.clientY
  const startW = width.value
  const startH = height.value
  const node = editor?.getNode?.(nodeId)
  const startPos = {
    x: node?.position?.x ?? 0,
    y: node?.position?.y ?? 0,
  }
  const lock = shape.value === 'square' || shape.value === 'circle'
  const fromW = edge.includes('w')
  const fromE = edge.includes('e')
  const fromN = edge.includes('n')
  const fromS = edge.includes('s')
  const onMove = (e) => {
    const dx = e.clientX - startX
    const dy = e.clientY - startY
    let nextW = startW
    let nextH = startH
    let nextX = startPos.x
    let nextY = startPos.y
    if (fromE) nextW = startW + dx
    if (fromW) {
      nextW = startW - dx
      nextX = startPos.x + dx
    }
    if (fromS) nextH = startH + dy
    if (fromN) {
      nextH = startH - dy
      nextY = startPos.y + dy
    }
    nextW = Math.min(2000, Math.max(40, nextW))
    nextH = Math.min(2000, Math.max(40, nextH))
    if (fromW) nextX = startPos.x + (startW - nextW)
    if (fromN) nextY = startPos.y + (startH - nextH)
    if (lock) {
      const side = Math.max(nextW, nextH)
      if (fromW) nextX = startPos.x + (startW - side)
      if (fromN) nextY = startPos.y + (startH - side)
      nextW = side
      nextH = side
    }
    patch(
      { width: nextW, height: nextH },
      { width: `${nextW}px`, height: `${nextH}px` },
      { x: nextX, y: nextY },
    )
  }
  const onUp = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    editor?.onNodeResized?.(nodeId)
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

function onSelect(ev) {
  editor?.selectNode?.(nodeId, ev)
}

function onDelete(ev) {
  ev?.stopPropagation?.()
  ev?.preventDefault?.()
  editor?.selectNode?.(nodeId, ev)
  editor?.deleteDevice?.()
}
</script>

<template>
  <!--
    Fill is non-interactive so device center handles under a city rectangle
    stay reachable. Grab the border (wide hit stroke), label, or grips to move.
  -->
  <div
    class="relative box-border pointer-events-none"
    :class="selected ? 'ring-2 ring-primary/50 ring-offset-1' : ''"
    :style="boxStyle"
  >
    <svg
      class="absolute inset-0 overflow-visible"
      :width="width"
      :height="height"
      aria-hidden="true"
      style="pointer-events: none"
    >
      <!-- Fill only (clicks pass through to devices). -->
      <rect
        v-if="shape === 'rectangle' || shape === 'square'"
        :x="shapeGeom.x"
        :y="shapeGeom.y"
        :width="shapeGeom.w"
        :height="shapeGeom.h"
        :fill="fillColor"
        :fill-opacity="fillOpacity"
        stroke="none"
      />
      <rect
        v-else-if="shape === 'rounded'"
        :x="shapeGeom.x"
        :y="shapeGeom.y"
        :width="shapeGeom.w"
        :height="shapeGeom.h"
        rx="18"
        ry="18"
        :fill="fillColor"
        :fill-opacity="fillOpacity"
        stroke="none"
      />
      <ellipse
        v-else-if="shape === 'circle' || shape === 'ellipse'"
        :cx="shapeGeom.cx"
        :cy="shapeGeom.cy"
        :rx="shapeGeom.rx"
        :ry="shapeGeom.ry"
        :fill="fillColor"
        :fill-opacity="fillOpacity"
        stroke="none"
      />
      <polygon
        v-else-if="shape === 'diamond'"
        :points="diamondPoints"
        :fill="fillColor"
        :fill-opacity="fillOpacity"
        stroke="none"
      />

      <!-- Wide transparent hit stroke, then visible border (both grab/select). -->
      <template v-if="shape === 'rectangle' || shape === 'square'">
        <rect
          class="map-shape-hit"
          :x="shapeGeom.x"
          :y="shapeGeom.y"
          :width="shapeGeom.w"
          :height="shapeGeom.h"
          fill="none"
          stroke="transparent"
          :stroke-width="hitStrokeWidth"
          @click.stop="onSelect($event)"
        />
        <rect
          class="map-shape-hit"
          :x="shapeGeom.x"
          :y="shapeGeom.y"
          :width="shapeGeom.w"
          :height="shapeGeom.h"
          fill="none"
          :stroke="strokeColor"
          :stroke-width="strokeWidth"
          :stroke-dasharray="dotted ? '6 4' : undefined"
          @click.stop="onSelect($event)"
        />
      </template>
      <template v-else-if="shape === 'rounded'">
        <rect
          class="map-shape-hit"
          :x="shapeGeom.x"
          :y="shapeGeom.y"
          :width="shapeGeom.w"
          :height="shapeGeom.h"
          rx="18"
          ry="18"
          fill="none"
          stroke="transparent"
          :stroke-width="hitStrokeWidth"
          @click.stop="onSelect($event)"
        />
        <rect
          class="map-shape-hit"
          :x="shapeGeom.x"
          :y="shapeGeom.y"
          :width="shapeGeom.w"
          :height="shapeGeom.h"
          rx="18"
          ry="18"
          fill="none"
          :stroke="strokeColor"
          :stroke-width="strokeWidth"
          :stroke-dasharray="dotted ? '6 4' : undefined"
          @click.stop="onSelect($event)"
        />
      </template>
      <template v-else-if="shape === 'circle' || shape === 'ellipse'">
        <ellipse
          class="map-shape-hit"
          :cx="shapeGeom.cx"
          :cy="shapeGeom.cy"
          :rx="shapeGeom.rx"
          :ry="shapeGeom.ry"
          fill="none"
          stroke="transparent"
          :stroke-width="hitStrokeWidth"
          @click.stop="onSelect($event)"
        />
        <ellipse
          class="map-shape-hit"
          :cx="shapeGeom.cx"
          :cy="shapeGeom.cy"
          :rx="shapeGeom.rx"
          :ry="shapeGeom.ry"
          fill="none"
          :stroke="strokeColor"
          :stroke-width="strokeWidth"
          :stroke-dasharray="dotted ? '6 4' : undefined"
          @click.stop="onSelect($event)"
        />
      </template>
      <template v-else-if="shape === 'diamond'">
        <polygon
          class="map-shape-hit"
          :points="diamondPoints"
          fill="none"
          stroke="transparent"
          :stroke-width="hitStrokeWidth"
          @click.stop="onSelect($event)"
        />
        <polygon
          class="map-shape-hit"
          :points="diamondPoints"
          fill="none"
          :stroke="strokeColor"
          :stroke-width="strokeWidth"
          :stroke-dasharray="dotted ? '6 4' : undefined"
          @click.stop="onSelect($event)"
        />
      </template>
    </svg>

    <div
      v-if="data.label"
      class="map-shape-chrome absolute inset-x-2 top-2 z-[1] cursor-grab truncate text-center text-sm active:cursor-grabbing"
      :style="labelStyle"
      @click.stop="onSelect($event)"
    >
      {{ data.label }}
    </div>

    <template v-if="editing && selected">
      <button
        type="button"
        class="map-shape-chrome nodrag nopan absolute -right-2 -top-2 z-50 flex size-7 items-center justify-center rounded-full border border-error bg-error text-sm font-bold leading-none text-white shadow-sm hover:brightness-110"
        title="Delete shape"
        @pointerdown.stop.prevent
        @click.stop="onDelete"
      >
        ×
      </button>
      <div
        class="map-shape-chrome nodrag nopan absolute left-2 right-2 top-0 z-40 h-1.5 -translate-y-1/2 cursor-ns-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize top"
        @pointerdown.stop="startResize('n', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute bottom-0 left-2 right-2 z-40 h-1.5 translate-y-1/2 cursor-ns-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize bottom"
        @pointerdown.stop="startResize('s', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute top-2 bottom-2 left-0 z-40 w-1.5 -translate-x-1/2 cursor-ew-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize left"
        @pointerdown.stop="startResize('w', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute top-2 bottom-2 right-0 z-40 w-1.5 translate-x-1/2 cursor-ew-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize right"
        @pointerdown.stop="startResize('e', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute left-0 top-0 z-40 size-2.5 -translate-x-1/2 -translate-y-1/2 cursor-nwse-resize rounded-sm bg-primary/70"
        title="Resize top-left"
        @pointerdown.stop="startResize('nw', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute right-0 top-0 z-40 size-2.5 translate-x-1/2 -translate-y-1/2 cursor-nesw-resize rounded-sm bg-primary/70"
        title="Resize top-right"
        @pointerdown.stop="startResize('ne', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute bottom-0 left-0 z-40 size-2.5 -translate-x-1/2 translate-y-1/2 cursor-nesw-resize rounded-sm bg-primary/70"
        title="Resize bottom-left"
        @pointerdown.stop="startResize('sw', $event)"
      />
      <div
        class="map-shape-chrome nodrag nopan absolute bottom-0 right-0 z-40 size-2.5 translate-x-1/2 translate-y-1/2 cursor-nwse-resize rounded-sm bg-primary/70"
        title="Resize bottom-right"
        @pointerdown.stop="startResize('se', $event)"
      />
    </template>
  </div>
</template>

<style scoped>
.map-shape-hit {
  pointer-events: stroke;
  cursor: grab;
}
.map-shape-hit:active {
  cursor: grabbing;
}
.map-shape-chrome {
  pointer-events: auto;
}
</style>
