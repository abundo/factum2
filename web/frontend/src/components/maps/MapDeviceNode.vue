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

const portHandleClass =
  '!bg-primary !w-3 !h-3 !border-2 !border-default !z-30'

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

function patch(dataPatch, stylePatch = null) {
  editor?.patchNode?.(nodeId, dataPatch, stylePatch)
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

function startPortDrag(port, ev) {
  if (!editing.value || !selected.value) return
  if (ev.button != null && ev.button !== 0) return
  ev.stopPropagation()
  ev.preventDefault()
  draggingPortId.value = port.id
  const el = ev.currentTarget?.closest?.('.vue-flow__node') || ev.currentTarget?.parentElement
  const onMove = (e) => {
    const box = el?.getBoundingClientRect?.()
    if (!box || box.width < 1 || box.height < 1) return
    let offset = 0.5
    if (port.side === 'left' || port.side === 'right') {
      offset = (e.clientY - box.top) / box.height
    } else {
      offset = (e.clientX - box.left) / box.width
    }
    offset = clampOffset(offset)
    patch({
      ports: ports.value.map((p) => (p.id === port.id ? { ...p, offset } : p)),
    })
  }
  const onUp = () => {
    draggingPortId.value = null
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

function startResize(ev) {
  if (!editing.value) return
  ev.stopPropagation()
  ev.preventDefault()
  const startX = ev.clientX
  const startY = ev.clientY
  const startW = width.value
  const startH = height.value
  const onMove = (e) => {
    const nextW = Math.min(800, Math.max(80, startW + (e.clientX - startX)))
    const nextH = Math.min(600, Math.max(48, startH + (e.clientY - startY)))
    patch({ width: nextW, height: nextH }, { width: `${nextW}px`, height: `${nextH}px` })
  }
  const onUp = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    editor?.onNodeResized?.(nodeId)
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

function onSelect() {
  editor?.selectNode?.(nodeId)
}
</script>

<template>
  <div
    class="relative rounded border bg-default px-3 py-2 text-sm shadow-sm cursor-grab active:cursor-grabbing box-border"
    :class="[borderClass, selected ? 'ring-2 ring-primary/50' : '']"
    :style="{ width: `${width}px`, height: `${height}px` }"
    @click.stop="onSelect"
  >
    <Handle
      id="left"
      type="source"
      :position="Position.Left"
      :connectable="editing"
      :class="sideHandleClass"
    />
    <Handle
      id="right"
      type="source"
      :position="Position.Right"
      :connectable="editing"
      :class="sideHandleClass"
    />
    <Handle
      id="top"
      type="source"
      :position="Position.Top"
      :connectable="editing"
      :class="sideHandleClass"
    />
    <Handle
      id="bottom"
      type="source"
      :position="Position.Bottom"
      :connectable="editing"
      :class="sideHandleClass"
    />

    <!-- Custom edge connection points (move/delete when node selected; connect when not). -->
    <Handle
      v-for="port in ports"
      :id="port.id"
      :key="port.id"
      type="source"
      :position="sidePosition(port.side)"
      :connectable="editing && !selected"
      :class="portHandleClass"
      :style="portStyle(port)"
      :title="selected ? 'Drag to move · right-click to delete' : 'Drag to connect'"
      @pointerdown="selected ? startPortDrag(port, $event) : undefined"
      @contextmenu="removePort(port.id, $event)"
    />

    <!-- Middle/body connect disc. -->
    <Handle
      id="body"
      type="source"
      :position="Position.Top"
      :connectable="editing"
      class="!left-1/2 !top-1/2 !bottom-auto !right-auto !-translate-x-1/2 !-translate-y-1/2 !w-8 !h-8 !rounded-full !border-2 !border-primary/50 !bg-primary/20 !z-10"
      title="Drag to connect (center)"
    />

    <div class="relative z-0 pr-1 overflow-hidden h-full">
      <div class="whitespace-nowrap font-medium truncate">
        {{ data.label || 'Device' }}
      </div>
      <div v-if="badge.text" class="text-[11px] mt-0.5" :class="badge.className">
        {{ badge.text }}
      </div>
      <div v-if="libre?.state" class="text-[11px] text-muted">LNMS {{ libre.state }}</div>
    </div>

    <!-- Add port affordances when selected. -->
    <template v-if="editing && selected">
      <button
        type="button"
        class="absolute -left-3 top-1/2 z-40 flex size-5 -translate-y-1/2 items-center justify-center rounded-full border border-default bg-default text-[10px] text-muted hover:text-default"
        title="Add left connection point"
        @click.stop="addPort('left')"
      >
        +
      </button>
      <button
        type="button"
        class="absolute -right-3 top-1/2 z-40 flex size-5 -translate-y-1/2 items-center justify-center rounded-full border border-default bg-default text-[10px] text-muted hover:text-default"
        title="Add right connection point"
        @click.stop="addPort('right')"
      >
        +
      </button>
      <button
        type="button"
        class="absolute left-1/2 -top-3 z-40 flex size-5 -translate-x-1/2 items-center justify-center rounded-full border border-default bg-default text-[10px] text-muted hover:text-default"
        title="Add top connection point"
        @click.stop="addPort('top')"
      >
        +
      </button>
      <button
        type="button"
        class="absolute left-1/2 -bottom-3 z-40 flex size-5 -translate-x-1/2 items-center justify-center rounded-full border border-default bg-default text-[10px] text-muted hover:text-default"
        title="Add bottom connection point"
        @click.stop="addPort('bottom')"
      >
        +
      </button>
      <div
        class="absolute bottom-0 right-0 z-40 size-3 cursor-se-resize rounded-sm bg-primary/40 hover:bg-primary/70"
        title="Resize"
        @pointerdown="startResize"
      />
    </template>
  </div>
</template>
