<script setup>
import { computed, inject, ref } from 'vue'
import { Handle, Position, useNodeId } from '@vue-flow/core'

const props = defineProps({
  data: {
    type: Object,
    required: true,
  },
})

const nodeId = useNodeId()
const editor = inject('mapEditor', null)

const status = computed(() => props.data?.live?.status || null)
const libre = computed(() => props.data?.live?.librenms || null)
const editing = computed(() => !!props.data?.editing)
const selected = computed(() => !!props.data?.selected)
const ports = computed(() => props.data?.ports || [])
const width = computed(() => Math.max(80, Number(props.data?.width) || 160))
const height = computed(() => Math.max(48, Number(props.data?.height) || 72))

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

const customStroke = computed(() => {
  const c = (props.data?.strokeColor || '').trim()
  return c || null
})

const customFill = computed(() => {
  const c = (props.data?.fillColor || '').trim()
  return c || null
})

const dottedBorder = computed(() => props.data?.strokeStyle === 'dotted')

const borderClass = computed(() => {
  if (customStroke.value) return ''
  const s = status.value
  if (!s) return 'border-default'
  if (s.quality === 'error') return 'border-error'
  if (s.quality === 'missing' || s.quality === 'stale') return 'border-muted'
  if (s.state === 'down' || s.state === 'critical' || s.state === 'unreachable') return 'border-error'
  if (s.state === 'ok' || s.state === 'up') return 'border-success'
  return 'border-default'
})

const cardStyle = computed(() => {
  const style = {
    width: `${width.value}px`,
    height: `${height.value}px`,
  }
  if (customFill.value) style.backgroundColor = customFill.value
  if (customStroke.value) {
    style.borderColor = customStroke.value
    style.borderWidth = '2px'
    style.borderStyle = dottedBorder.value ? 'dotted' : 'solid'
  } else if (dottedBorder.value) {
    style.borderStyle = 'dotted'
  }
  return style
})

const labelStyle = computed(() => {
  const style = {}
  const fam = (props.data?.fontFamily || '').trim()
  if (fam) style.fontFamily = fam
  const size = Number(props.data?.fontSize)
  if (Number.isFinite(size) && size > 0) style.fontSize = `${size}px`
  if (props.data?.fontBold) style.fontWeight = '700'
  else style.fontWeight = '500'
  if (props.data?.fontItalic) style.fontStyle = 'italic'
  const fc = (props.data?.fontColor || '').trim()
  if (fc) style.color = fc
  const bg = (props.data?.textBgColor || '').trim()
  if (bg) {
    style.backgroundColor = bg
    style.borderRadius = '2px'
    style.padding = '0 2px'
  }
  return style
})

const sideHandleClass =
  '!bg-primary !w-2.5 !h-2.5 !border-2 !border-default !z-20'

const portHandleClass =
  '!bg-primary !w-3.5 !h-3.5 !border-2 !border-default !z-30'

/*
  Vue Flow Position.Top attaches edges to the TOP of the handle rect, so a
  32px disc would sit ~16px above true center. Keep a 2×2 geometry handle at
  the box center; ::before draws the ring and expands the hit target without
  changing offsetWidth/offsetHeight used for endpoint math.
*/
const bodyHandleStyle = computed(() => ({
  left: '50%',
  top: '50%',
  right: 'auto',
  bottom: 'auto',
  margin: '0',
  transform: 'translate(-50%, -50%)',
  width: '2px',
  height: '2px',
  minWidth: '2px',
  minHeight: '2px',
  border: 'none',
  borderRadius: '0',
  background: 'transparent',
  opacity: 1,
  zIndex: 25,
  pointerEvents: editing.value ? 'auto' : 'none',
}))

function sidePosition(side) {
  if (side === 'left') return Position.Left
  if (side === 'right') return Position.Right
  if (side === 'bottom') return Position.Bottom
  return Position.Top
}

function clampOffset(v) {
  return Math.min(0.92, Math.max(0.08, Number(v) || 0.5))
}

function portStyle(port) {
  const o = clampOffset(port.offset)
  if (port.side === 'left') {
    return { top: `${o * 100}%`, left: 0, transform: 'translate(-50%, -50%)' }
  }
  if (port.side === 'right') {
    return { top: `${o * 100}%`, right: 0, left: 'auto', transform: 'translate(50%, -50%)' }
  }
  if (port.side === 'bottom') {
    return { left: `${o * 100}%`, bottom: 0, top: 'auto', transform: 'translate(-50%, 50%)' }
  }
  return { left: `${o * 100}%`, top: 0, transform: 'translate(-50%, -50%)' }
}

/** Larger grab target centered on the port (selected / move mode). */
function portDragHitStyle(port) {
  const o = clampOffset(port.offset)
  if (port.side === 'left') {
    return { top: `${o * 100}%`, left: 0, transform: 'translate(-50%, -50%)' }
  }
  if (port.side === 'right') {
    return { top: `${o * 100}%`, right: 0, left: 'auto', transform: 'translate(50%, -50%)' }
  }
  if (port.side === 'bottom') {
    return { left: `${o * 100}%`, bottom: 0, top: 'auto', transform: 'translate(-50%, 50%)' }
  }
  return { left: `${o * 100}%`, top: 0, transform: 'translate(-50%, -50%)' }
}

/** Delete button sits just inside the card near the port. */
function portDeleteStyle(port) {
  const o = clampOffset(port.offset)
  if (port.side === 'left') {
    return { top: `${o * 100}%`, left: '12px', transform: 'translateY(-50%)' }
  }
  if (port.side === 'right') {
    return { top: `${o * 100}%`, right: '12px', transform: 'translateY(-50%)' }
  }
  if (port.side === 'bottom') {
    return { left: `${o * 100}%`, bottom: '12px', transform: 'translateX(-50%)' }
  }
  return { left: `${o * 100}%`, top: '12px', transform: 'translateX(-50%)' }
}

function patch(dataPatch, stylePatch = null, positionPatch = null) {
  editor?.patchNode?.(nodeId, dataPatch, stylePatch, positionPatch)
}

function addPort(side) {
  if (!editing.value) return
  const id = `port-${Date.now().toString(36)}`
  patch({ ports: [...ports.value, { id, side, offset: 0.5 }] })
}

function removePort(portId, ev) {
  ev?.stopPropagation?.()
  ev?.preventDefault?.()
  if (!editing.value) return
  if (!editor?.canDeletePort?.(nodeId, portId)) {
    return
  }
  patch({ ports: ports.value.filter((p) => p.id !== portId) })
}

const draggingPortId = ref(null)
const hoveredPortId = ref(null)
let hoverLeaveTimer = null

function enterPort(portId) {
  if (hoverLeaveTimer) {
    clearTimeout(hoverLeaveTimer)
    hoverLeaveTimer = null
  }
  hoveredPortId.value = portId
}

function leavePort() {
  if (hoverLeaveTimer) clearTimeout(hoverLeaveTimer)
  hoverLeaveTimer = setTimeout(() => {
    hoveredPortId.value = null
    hoverLeaveTimer = null
  }, 180)
}

function startPortDrag(port, ev) {
  if (!editing.value || !selected.value) return
  if (ev.button != null && ev.button !== 0) return
  ev.stopPropagation()
  ev.preventDefault()
  const target = ev.currentTarget
  const nodeEl = target?.closest?.('.vue-flow__node')
  if (!nodeEl) return
  draggingPortId.value = port.id
  enterPort(port.id)
  try {
    target.setPointerCapture?.(ev.pointerId)
  } catch {
    /* ignore */
  }
  const portId = port.id
  const side = port.side
  const onMove = (e) => {
    const box = nodeEl.getBoundingClientRect()
    if (!box || box.width < 1 || box.height < 1) return
    let offset = 0.5
    if (side === 'left' || side === 'right') {
      offset = (e.clientY - box.top) / box.height
    } else {
      offset = (e.clientX - box.left) / box.width
    }
    offset = clampOffset(offset)
    const nextPorts = (ports.value || []).map((p) =>
      p.id === portId ? { ...p, side: p.side, id: p.id, offset } : p,
    )
    patch({ ports: nextPorts })
  }
  const onUp = (e) => {
    draggingPortId.value = null
    try {
      target.releasePointerCapture?.(e.pointerId)
    } catch {
      /* ignore */
    }
    target.removeEventListener('pointermove', onMove)
    target.removeEventListener('pointerup', onUp)
    target.removeEventListener('pointercancel', onUp)
  }
  target.addEventListener('pointermove', onMove)
  target.addEventListener('pointerup', onUp)
  target.addEventListener('pointercancel', onUp)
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
    nextW = Math.min(800, Math.max(80, nextW))
    nextH = Math.min(600, Math.max(48, nextH))
    if (fromW) nextX = startPos.x + (startW - nextW)
    if (fromN) nextY = startPos.y + (startH - nextH)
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

function onDeleteDevice(ev) {
  ev?.stopPropagation?.()
  ev?.preventDefault?.()
  editor?.selectNode?.(nodeId, ev)
  editor?.deleteDevice?.()
}
</script>

<template>
  <div
    class="relative rounded border bg-default px-3 py-2 text-sm shadow-sm cursor-grab active:cursor-grabbing box-border"
    :class="[borderClass, selected ? 'ring-2 ring-primary/50' : '']"
    :style="cardStyle"
    @click.stop="onSelect($event)"
  >
    <Handle
      id="left"
      type="source"
      :position="Position.Left"
      :connectable="editing"
      :class="[sideHandleClass, editing ? '' : '!opacity-0']"
    />
    <Handle
      id="right"
      type="source"
      :position="Position.Right"
      :connectable="editing"
      :class="[sideHandleClass, editing ? '' : '!opacity-0']"
    />
    <Handle
      id="top"
      type="source"
      :position="Position.Top"
      :connectable="editing"
      :class="[sideHandleClass, editing ? '' : '!opacity-0']"
    />
    <Handle
      id="bottom"
      type="source"
      :position="Position.Bottom"
      :connectable="editing"
      :class="[sideHandleClass, editing ? '' : '!opacity-0']"
    />

    <!--
      Port Handles stay for edge geometry / connect when not selected.
      When selected, pointer-events off so a dedicated nodrag hit target can move them.
    -->
    <Handle
      v-for="port in ports"
      :id="port.id"
      :key="port.id"
      type="source"
      :position="sidePosition(port.side)"
      :connectable="editing && !selected"
      :class="[
        portHandleClass,
        editing ? '' : '!opacity-0',
        selected ? '!pointer-events-none' : '',
      ]"
      :style="portStyle(port)"
      :title="selected ? undefined : 'Drag to connect from this point'"
    />

    <!--
      Body/center geometry handle (2×2 at true center). Visual ring + hit area
      via ::before (see scoped CSS) so links and edge-updater drops land on center.
    -->
    <Handle
      id="body"
      type="source"
      :position="Position.Top"
      :connectable="editing"
      :connectable-start="editing"
      :connectable-end="editing"
      class="map-device-body-handle"
      :class="editing ? 'map-device-body-handle--edit' : 'map-device-body-handle--view'"
      :style="bodyHandleStyle"
      title="Drag to connect from center"
    />

    <div class="relative z-0 pr-1 overflow-hidden h-full pointer-events-none">
      <div class="whitespace-nowrap font-medium truncate" :style="labelStyle">
        {{ data.label || 'Device' }}
      </div>
      <div v-if="badge.text" class="text-[11px] mt-0.5" :class="badge.className">
        {{ badge.text }}
      </div>
      <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>
    </div>

    <template v-if="editing && selected">
      <button
        type="button"
        class="nodrag nopan absolute -right-2 -top-2 z-50 flex size-7 items-center justify-center rounded-full border border-error bg-error text-sm font-bold leading-none text-white shadow-sm hover:brightness-110"
        title="Delete device from map"
        @pointerdown.stop.prevent
        @click.stop="onDeleteDevice"
      >
        ×
      </button>
      <!--
        nodrag + pointerdown.stop: Vue Flow starts node drag on pointerdown,
        so click.stop alone is not enough for the + controls.
      -->
      <button
        type="button"
        class="nodrag nopan absolute -left-3.5 top-1/2 z-40 flex size-6 -translate-y-1/2 items-center justify-center rounded-full border-2 border-primary bg-default text-xs font-bold text-primary shadow-sm hover:bg-primary/10"
        title="Add connection point on left edge"
        @pointerdown.stop.prevent
        @click.stop="addPort('left')"
      >
        +
      </button>
      <button
        type="button"
        class="nodrag nopan absolute -right-3.5 top-1/2 z-40 flex size-6 -translate-y-1/2 items-center justify-center rounded-full border-2 border-primary bg-default text-xs font-bold text-primary shadow-sm hover:bg-primary/10"
        title="Add connection point on right edge"
        @pointerdown.stop.prevent
        @click.stop="addPort('right')"
      >
        +
      </button>
      <button
        type="button"
        class="nodrag nopan absolute left-1/2 -top-3.5 z-40 flex size-6 -translate-x-1/2 items-center justify-center rounded-full border-2 border-primary bg-default text-xs font-bold text-primary shadow-sm hover:bg-primary/10"
        title="Add connection point on top edge"
        @pointerdown.stop.prevent
        @click.stop="addPort('top')"
      >
        +
      </button>
      <button
        type="button"
        class="nodrag nopan absolute left-1/2 -bottom-3.5 z-40 flex size-6 -translate-x-1/2 items-center justify-center rounded-full border-2 border-primary bg-default text-xs font-bold text-primary shadow-sm hover:bg-primary/10"
        title="Add connection point on bottom edge"
        @pointerdown.stop.prevent
        @click.stop="addPort('bottom')"
      >
        +
      </button>

      <!-- Move hit target: nodrag + pointer capture; primary action is drag along the edge. -->
      <div
        v-for="port in ports"
        :key="`drag-${port.id}`"
        class="nodrag nopan absolute z-[45] size-7 cursor-grab rounded-full active:cursor-grabbing"
        :class="draggingPortId === port.id ? 'bg-primary/25' : 'bg-transparent hover:bg-primary/15'"
        :style="portDragHitStyle(port)"
        title="Drag along the edge to move this connection point"
        @pointerenter="enterPort(port.id)"
        @pointerleave="leavePort()"
        @pointerdown.stop.prevent="startPortDrag(port, $event)"
        @contextmenu.prevent="removePort(port.id, $event)"
      />

      <!-- × only while hovering that port. -->
      <button
        v-for="port in ports"
        v-show="hoveredPortId === port.id && draggingPortId !== port.id"
        :key="`del-${port.id}`"
        type="button"
        class="nodrag nopan absolute z-[50] flex size-4 items-center justify-center rounded-full bg-error text-[10px] font-bold leading-none text-white shadow-sm"
        :style="portDeleteStyle(port)"
        title="Delete connection point"
        @pointerenter="enterPort(port.id)"
        @pointerleave="leavePort()"
        @pointerdown.stop.prevent
        @click.stop="removePort(port.id, $event)"
      >
        ×
      </button>

      <!-- Edge / corner resize (inside border so they don't clash with + port buttons). -->
      <div
        class="nodrag nopan absolute left-3 right-3 top-0 z-40 h-1.5 cursor-ns-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize top"
        @pointerdown.stop="startResize('n', $event)"
      />
      <div
        class="nodrag nopan absolute bottom-0 left-3 right-3 z-40 h-1.5 cursor-ns-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize bottom"
        @pointerdown.stop="startResize('s', $event)"
      />
      <div
        class="nodrag nopan absolute top-3 bottom-3 left-0 z-40 w-1.5 cursor-ew-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize left"
        @pointerdown.stop="startResize('w', $event)"
      />
      <div
        class="nodrag nopan absolute top-3 bottom-3 right-0 z-40 w-1.5 cursor-ew-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize right"
        @pointerdown.stop="startResize('e', $event)"
      />
      <div
        class="nodrag nopan absolute left-0 top-0 z-40 size-2.5 cursor-nwse-resize rounded-sm bg-primary/70"
        title="Resize top-left"
        @pointerdown.stop="startResize('nw', $event)"
      />
      <div
        class="nodrag nopan absolute right-0 top-0 z-40 size-2.5 cursor-nesw-resize rounded-sm bg-primary/70"
        title="Resize top-right"
        @pointerdown.stop="startResize('ne', $event)"
      />
      <div
        class="nodrag nopan absolute bottom-0 left-0 z-40 size-2.5 cursor-nesw-resize rounded-sm bg-primary/70"
        title="Resize bottom-left"
        @pointerdown.stop="startResize('sw', $event)"
      />
      <div
        class="nodrag nopan absolute bottom-0 right-0 z-40 size-2.5 cursor-nwse-resize rounded-sm bg-primary/70"
        title="Resize bottom-right"
        @pointerdown.stop="startResize('se', $event)"
      />
    </template>
  </div>
</template>

<style scoped>
/* ::before is painted/hit-tested but not part of offsetWidth used for edge math. */
.map-device-body-handle.map-device-body-handle--edit::before {
  content: '';
  position: absolute;
  left: 50%;
  top: 50%;
  width: 32px;
  height: 32px;
  transform: translate(-50%, -50%);
  border-radius: 9999px;
  border: 2px solid color-mix(in oklab, var(--ui-primary) 50%, transparent);
  background: color-mix(in oklab, var(--ui-primary) 20%, transparent);
  pointer-events: auto;
}
.map-device-body-handle.map-device-body-handle--view::before {
  content: none;
}
</style>
