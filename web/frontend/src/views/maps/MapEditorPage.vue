<script setup>
import { computed, markRaw, nextTick, onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { VueFlow, ConnectionMode } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import { getConnectionPair } from '@/api/connections'
import { getDevices } from '@/api/devices'
import { getMap, getMapState, saveMap } from '@/api/maps'
import BidirectionalLinkEdge from '@/components/maps/BidirectionalLinkEdge.vue'
import MapColorSwatch from '@/components/maps/MapColorSwatch.vue'
import MapDeviceNode from '@/components/maps/MapDeviceNode.vue'
import MapShapeNode from '@/components/maps/MapShapeNode.vue'
import { useConfirm } from '@/composables/useConfirm'
import { confirmDiscard, useFormGuard, useUnsaved } from '@/composables/useFormGuard'
import { useAuthStore } from '@/stores/auth'
import { wideModal } from '@/utils/form'
import { compareInterfaceName } from '@/utils/interfaceNames'

const LIVE_POLL_MS = 5000

defineOptions({ name: 'MapEditorPage' })

const route = useRoute()
const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const canWrite = computed(() => authStore.canWrite)

const mapId = computed(() => Number(route.params.id))
const editing = computed(() => route.query.mode === 'edit' && canWrite.value)

const loading = ref(true)
const saving = ref(false)
const error = ref(null)
const mapRow = ref(null)
const name = ref('')
const revision = ref(1)
const nodes = ref([])
const edges = ref([])
const dirty = ref(false)
const flowRef = ref(null)
const liveState = ref(null)
const liveError = ref(null)
const liveProviders = ref(null)
let liveTimer = null

const devices = ref([])
const pickDeviceId = ref(undefined)
const shapeDragType = ref(null)

const createOpen = ref(false)
const editingEdgeId = ref(null)
const createFromNode = ref('')
const createToNode = ref('')
const createFromDevice = ref(null)
const createToDevice = ref(null)
const pickA = ref(null)
const pickB = ref(null)
const createLoading = ref(false)
/** Handles from the last @connect (body vs edge); used when saving a new link. */
const pendingConnect = ref({ sourceHandle: null, targetHandle: null })
/**
 * Per-end attach in the link dialog.
 * Values: 'center' | 'nearest' | 'left'|'right'|'top'|'bottom' | 'port-…'
 */
const sourceAttach = ref('nearest')
const targetAttach = ref('nearest')
/** Primary/last selected node (sidebar details). */
const selectedNodeId = ref(null)
/** All selected node ids (Ctrl/Cmd/Shift+click multi-select). */
const selectedNodeIds = ref([])
const selectedEdgeId = ref(null)
const sidebarWidth = ref(280)
const SIDEBAR_MIN = 220
const SIDEBAR_MAX = 480
/** Live preview while dragging a link end: { edgeId, which, x, y } in flow coords. */
const edgeEndDrag = ref(null)
/**
 * Marquee box-select on empty pane.
 * { start:{x,y}, end:{x,y}, additive } in flow coords while dragging; null otherwise.
 */
const marquee = ref(null)
const panOnDrag = computed(() => (editing.value ? [1, 2] : true))

const DEFAULT_NODE_W = 160
const DEFAULT_NODE_H = 72
const DEFAULT_SHAPE_W = 240
const DEFAULT_SHAPE_H = 160
/** Default translucent fill for new grouping shapes (0–1). Not a minimum. */
const DEFAULT_SHAPE_FILL_OPACITY = 0.25
const SHAPE_MIME = 'application/factum-map-shape'

const SHAPE_TYPE_ITEMS = [
  { label: 'Rectangle', value: 'rectangle' },
  { label: 'Square', value: 'square' },
  { label: 'Rounded', value: 'rounded' },
  { label: 'Circle', value: 'circle' },
  { label: 'Ellipse', value: 'ellipse' },
  { label: 'Diamond', value: 'diamond' },
]

function coerceFillOpacity(raw, fallback = DEFAULT_SHAPE_FILL_OPACITY) {
  if (raw === 0 || raw === '0') return 0
  const n = Number(raw)
  if (Number.isFinite(n)) return Math.min(1, Math.max(0, n))
  return fallback
}

function formatFillOpacityPct(raw) {
  return `${Math.round(coerceFillOpacity(raw) * 100)}%`
}

const FONT_FAMILY_ITEMS = [
  { label: 'Default', value: '' },
  { label: 'Sans', value: 'ui-sans-serif, system-ui, sans-serif' },
  { label: 'Serif', value: 'ui-serif, Georgia, Cambria, serif' },
  { label: 'Mono', value: 'ui-monospace, SFMono-Regular, Menlo, monospace' },
  { label: 'Display', value: 'Georgia, "Times New Roman", serif' },
]

const FONT_SIZE_ITEMS = [10, 11, 12, 13, 14, 16, 18, 20].map((n) => ({
  label: `${n}px`,
  value: n,
}))

const EDGE_PATH_ITEMS = [
  { label: 'Bezier (default)', value: 'bezier' },
  { label: 'Simple bezier', value: 'simplebezier' },
  { label: 'Straight', value: 'straight' },
  { label: 'Step', value: 'step' },
  { label: 'Smooth step', value: 'smoothstep' },
]

function normalizeEdgePathType(raw) {
  const t = (raw || '').toLowerCase()
  if (t === 'default' || t === 'bezier' || t === '') return 'bezier'
  if (t === 'simplebezier' || t === 'simple-bezier') return 'simplebezier'
  if (t === 'straight' || t === 'step' || t === 'smoothstep') return t
  return 'bezier'
}

const selectedNode = computed(() => nodes.value.find((n) => n.id === selectedNodeId.value) || null)
const selectedEdge = computed(() => edges.value.find((e) => e.id === selectedEdgeId.value) || null)
const selectedIsShape = computed(() => selectedNode.value?.type === 'shape')
const selectedCount = computed(() => selectedNodeIds.value.length)
const multiSelected = computed(() => selectedNodeIds.value.length > 1)
const showSidebar = computed(
  () => !!(selectedNodeIds.value.length || selectedEdgeId.value || editing.value),
)
const canReorderSelection = computed(() => editing.value && selectedNodeIds.value.length > 0)

function isShapeNode(n) {
  return n?.type === 'shape' || n?.data?.kind === 'shape'
}

function nodeZ(n) {
  const z = Number(n?.zIndex)
  return Number.isFinite(z) ? z : 0
}

/** Depth under parents (0 = top-level). Used to order parents before children. */
function parentDepth(n, byId) {
  let d = 0
  let pid = n?.parentNode
  const seen = new Set()
  while (pid && byId.has(pid) && !seen.has(pid)) {
    seen.add(pid)
    d += 1
    pid = byId.get(pid)?.parentNode
  }
  return d
}

function orderNodesParentsFirst(list) {
  const byId = new Map(list.map((n) => [n.id, n]))
  return [...list].sort((a, b) => parentDepth(a, byId) - parentDepth(b, byId))
}

/** True if ancestorId is on nodeId's parent chain. */
function isAncestorOf(ancestorId, nodeId) {
  if (!ancestorId || !nodeId || ancestorId === nodeId) return false
  let pid = getNode(nodeId)?.parentNode
  const seen = new Set()
  while (pid) {
    if (pid === ancestorId) return true
    if (seen.has(pid)) break
    seen.add(pid)
    pid = getNode(pid)?.parentNode
  }
  return false
}

function absolutePosition(n) {
  if (!n) return { x: 0, y: 0 }
  if (n.computedPosition && Number.isFinite(n.computedPosition.x) && Number.isFinite(n.computedPosition.y)) {
    return { x: n.computedPosition.x, y: n.computedPosition.y }
  }
  let x = Number(n.position?.x) || 0
  let y = Number(n.position?.y) || 0
  let pid = n.parentNode
  const seen = new Set([n.id])
  while (pid) {
    if (seen.has(pid)) break
    seen.add(pid)
    const p = getNode(pid)
    if (!p) break
    x += Number(p.position?.x) || 0
    y += Number(p.position?.y) || 0
    pid = p.parentNode
  }
  return { x, y }
}

function nodeSize(n) {
  const fallbackW = isShapeNode(n) ? DEFAULT_SHAPE_W : DEFAULT_NODE_W
  const fallbackH = isShapeNode(n) ? DEFAULT_SHAPE_H : DEFAULT_NODE_H
  const w = Number(n?.dimensions?.width || n?.width || n?.data?.width) || fallbackW
  const h = Number(n?.dimensions?.height || n?.height || n?.data?.height) || fallbackH
  return { w, h }
}

/**
 * Attach node under a shape (Vue Flow parentNode). Positions stay visually fixed
 * by converting absolute → relative. parentId null clears the group link.
 */
function setNodeParent(nodeId, parentId) {
  if (!editing.value || !nodeId) return
  const node = getNode(nodeId)
  if (!node) return
  const nextParent = parentId || null
  if ((node.parentNode || null) === nextParent) return
  if (nextParent) {
    if (nextParent === nodeId) return
    const parent = getNode(nextParent)
    if (!parent || !isShapeNode(parent)) return
    if (isAncestorOf(nodeId, nextParent)) return
  }
  const abs = absolutePosition(node)
  nodes.value = orderNodesParentsFirst(
    nodes.value.map((n) => {
      if (n.id !== nodeId) return n
      if (!nextParent) {
        return { ...n, parentNode: undefined, position: { x: abs.x, y: abs.y } }
      }
      const pAbs = absolutePosition(getNode(nextParent))
      return {
        ...n,
        parentNode: nextParent,
        position: { x: abs.x - pAbs.x, y: abs.y - pAbs.y },
      }
    }),
  )
  dirty.value = true
}

function detachChildrenOf(parentId) {
  const kids = nodes.value.filter((n) => n.parentNode === parentId).map((n) => n.id)
  for (const id of kids) setNodeParent(id, null)
}

function findBestContainingShape(nodeId, bounds) {
  let bestId = null
  let bestArea = Infinity
  for (const s of nodes.value) {
    if (!isShapeNode(s) || s.id === nodeId) continue
    if (isAncestorOf(nodeId, s.id)) continue
    const sb = nodeFlowBounds(s)
    if (!rectContains(sb, bounds)) continue
    const area = Math.max(1, (sb.x2 - sb.x1) * (sb.y2 - sb.y1))
    if (area < bestArea) {
      bestArea = area
      bestId = s.id
    }
  }
  return bestId
}

/** After a drag, nest into / leave the shape that fully contains the node. */
function syncParentsAfterDrag(draggedIds) {
  if (!editing.value || !draggedIds?.length) return
  const dragged = new Set(draggedIds)
  for (const id of draggedIds) {
    const n = getNode(id)
    if (!n) continue
    // Parent (or ancestor) was also dragged — membership unchanged.
    if ([...dragged].some((d) => d !== id && isAncestorOf(d, id))) continue
    const bounds = nodeFlowBounds(n)
    const current = n.parentNode || null
    if (current) {
      const parent = getNode(current)
      if (parent && rectContains(nodeFlowBounds(parent), bounds)) {
        const better = findBestContainingShape(id, bounds)
        if (better && better !== current) setNodeParent(id, better)
        continue
      }
      setNodeParent(id, null)
    }
    const best = findBestContainingShape(id, bounds)
    if (best) setNodeParent(id, best)
  }
}

function parentLabel(parentId) {
  const p = getNode(parentId)
  if (!p) return parentId || '—'
  const label = (p.data?.label || '').trim()
  if (label) return label
  return `${normalizeShapeType(p.data?.shape)} shape`
}

function childCount(parentId) {
  return nodes.value.filter((n) => n.parentNode === parentId).length
}

const canGroupSelection = computed(() => {
  if (!editing.value || selectedNodeIds.value.length < 2) return false
  const selected = nodes.value.filter((n) => selectedNodeIds.value.includes(n.id))
  return selected.filter((n) => isShapeNode(n)).length === 1
})

function groupSelectionIntoShape() {
  if (!canGroupSelection.value) {
    toast.add({
      color: 'warning',
      title: 'Select one shape plus objects',
      description: 'Exactly one shape in the selection becomes the group container.',
    })
    return
  }
  const selected = nodes.value.filter((n) => selectedNodeIds.value.includes(n.id))
  const parent = selected.find((n) => isShapeNode(n))
  if (!parent) return
  for (const n of selected) {
    if (n.id === parent.id) continue
    setNodeParent(n.id, parent.id)
  }
  toast.add({ color: 'success', title: 'Grouped into shape' })
}

function ungroupSelected() {
  if (!editing.value) return
  for (const id of selectedNodeIds.value) {
    const n = getNode(id)
    if (n?.parentNode) setNodeParent(id, null)
  }
}

/** Avoid double-move: deselect children when a parent is also selected before drag. */
function onNodeDragStart(ev) {
  if (!editing.value) return
  const dragged = ev?.nodes || (ev?.node ? [ev.node] : [])
  if (!dragged.length) return
  const ids = new Set(dragged.map((n) => n.id))
  const drop = []
  for (const n of dragged) {
    if ([...ids].some((d) => d !== n.id && isAncestorOf(d, n.id))) drop.push(n.id)
  }
  if (!drop.length) return
  const dropSet = new Set(drop)
  applyNodeSelection(selectedNodeIds.value.filter((id) => !dropSet.has(id)))
}

function onNodeDragStop(ev) {
  if (!editing.value) return
  const dragged = ev?.nodes || (ev?.node ? [ev.node] : [])
  const ids = dragged.map((n) => n.id).filter(Boolean)
  if (!ids.length && ev?.node?.id) ids.push(ev.node.id)
  syncParentsAfterDrag(ids)
  applyNearestHandlesToEdges()
  dirty.value = true
}

function nextZIndex() {
  let max = 0
  for (const n of nodes.value) max = Math.max(max, nodeZ(n))
  return max + 1
}

function applyNodeSelection(ids) {
  const set = new Set(ids)
  selectedNodeIds.value = ids
  selectedNodeId.value = ids.length ? ids[ids.length - 1] : null
  selectedEdgeId.value = null
  nodes.value = nodes.value.map((n) => {
    const on = set.has(n.id)
    return {
      ...n,
      selected: on,
      data: { ...n.data, selected: on },
    }
  })
  edges.value = edges.value.map((e) => ({ ...e, selected: false }))
}

function normalizeShapeType(raw) {
  const t = (raw || '').toLowerCase()
  if (['rectangle', 'square', 'rounded', 'circle', 'ellipse', 'diamond'].includes(t)) return t
  return 'rectangle'
}

function defaultShapeSize(shape) {
  if (shape === 'square' || shape === 'circle') {
    return { width: 180, height: 180 }
  }
  if (shape === 'diamond') {
    return { width: 200, height: 200 }
  }
  return { width: DEFAULT_SHAPE_W, height: DEFAULT_SHAPE_H }
}

function patchNode(nodeId, dataPatch, stylePatch = null, positionPatch = null) {
  if (!editing.value || !nodeId) return
  nodes.value = nodes.value.map((n) => {
    if (n.id !== nodeId) return n
    const data = { ...n.data, ...dataPatch }
    const next = { ...n, data }
    if (stylePatch) {
      next.style = { ...n.style, ...stylePatch }
      if (data.width) next.width = data.width
      if (data.height) next.height = data.height
    }
    if (positionPatch) {
      next.position = {
        x: Number.isFinite(positionPatch.x) ? positionPatch.x : n.position.x,
        y: Number.isFinite(positionPatch.y) ? positionPatch.y : n.position.y,
      }
    }
    return next
  })
  dirty.value = true
}

function getNode(nodeId) {
  return nodes.value.find((n) => n.id === nodeId) || null
}

function patchEdge(edgeId, dataPatch) {
  if (!editing.value || !edgeId) return
  edges.value = edges.value.map((e) => {
    if (e.id !== edgeId) return e
    return { ...e, data: { ...e.data, ...dataPatch } }
  })
  dirty.value = true
}

function setSelectedNodeStyle(field, value) {
  const id = selectedNodeId.value
  if (!id || !editing.value) return
  const v = typeof value === 'string' ? value.trim() : value
  patchNode(id, { [field]: v || undefined })
}

function setSelectedEdgeStyle(field, value) {
  const id = selectedEdgeId.value
  if (!id || !editing.value) return
  const v = typeof value === 'string' ? value.trim() : value
  patchEdge(id, { [field]: v || undefined })
}

function setSelectedNodeFont(field, value) {
  const id = selectedNodeId.value
  if (!id || !editing.value) return
  if (field === 'fontBold' || field === 'fontItalic') {
    patchNode(id, { [field]: !!value })
    return
  }
  if (field === 'fontSize') {
    const n = Number(value)
    patchNode(id, { fontSize: Number.isFinite(n) && n > 0 ? n : undefined })
    return
  }
  const v = typeof value === 'string' ? value.trim() : value
  patchNode(id, { [field]: v || undefined })
}

function setSelectedEdgeFont(field, value) {
  const id = selectedEdgeId.value
  if (!id || !editing.value) return
  if (field === 'fontBold' || field === 'fontItalic') {
    patchEdge(id, { [field]: !!value })
    return
  }
  if (field === 'fontSize') {
    const n = Number(value)
    patchEdge(id, { fontSize: Number.isFinite(n) && n > 0 ? n : undefined })
    return
  }
  const v = typeof value === 'string' ? value.trim() : value
  patchEdge(id, { [field]: v || undefined })
}

function clearCanvasSelection() {
  selectedNodeId.value = null
  selectedNodeIds.value = []
  selectedEdgeId.value = null
  nodes.value = nodes.value.map((n) => ({
    ...n,
    selected: false,
    data: { ...n.data, selected: false },
  }))
  edges.value = edges.value.map((e) => ({ ...e, selected: false }))
}

/**
 * Select a node. Ctrl/Cmd or Shift+click adds/toggles (multi-select).
 * Plain click replaces the selection.
 */
function selectNode(nodeId, ev = null) {
  if (nodeId == null) {
    clearCanvasSelection()
    return
  }
  const additive = !!(ev && (ev.ctrlKey || ev.metaKey || ev.shiftKey))
  if (additive) {
    const cur = selectedNodeIds.value.filter((id) => nodes.value.some((n) => n.id === id))
    const idx = cur.indexOf(nodeId)
    let next
    if (idx >= 0) {
      next = cur.filter((id) => id !== nodeId)
    } else {
      next = [...cur, nodeId]
    }
    applyNodeSelection(next)
    return
  }
  applyNodeSelection([nodeId])
}

function selectEdge(edgeId) {
  if (!edgeId) {
    clearCanvasSelection()
    return
  }
  selectedEdgeId.value = edgeId
  selectedNodeId.value = null
  selectedNodeIds.value = []
  nodes.value = nodes.value.map((n) => ({
    ...n,
    selected: false,
    data: { ...n.data, selected: false },
  }))
  edges.value = edges.value.map((e) => ({ ...e, selected: e.id === edgeId }))
}

function orderedNodeIds() {
  return [...nodes.value]
    .sort((a, b) => nodeZ(a) - nodeZ(b) || String(a.id).localeCompare(String(b.id)))
    .map((n) => n.id)
}

function applyZOrder(orderedIds) {
  const zById = new Map()
  orderedIds.forEach((id, i) => zById.set(id, i + 1))
  nodes.value = nodes.value.map((n) => {
    const z = zById.has(n.id) ? zById.get(n.id) : nodeZ(n)
    return {
      ...n,
      zIndex: z,
      style: { ...n.style, zIndex: z },
    }
  })
  dirty.value = true
}

/** Move the current selection as a group in paint order. */
function reorderSelection(dir) {
  if (!canReorderSelection.value) return
  const selected = new Set(selectedNodeIds.value)
  if (!selected.size) return
  const order = orderedNodeIds()
  const block = order.filter((id) => selected.has(id))
  const rest = order.filter((id) => !selected.has(id))
  if (!block.length) return

  let insertAt = 0
  if (dir === 'top') {
    insertAt = rest.length
  } else if (dir === 'bottom') {
    insertAt = 0
  } else {
    const firstSel = order.findIndex((id) => selected.has(id))
    let cur = 0
    for (let i = 0; i < firstSel; i++) {
      if (!selected.has(order[i])) cur++
    }
    if (dir === 'up') insertAt = Math.min(rest.length, cur + 1)
    else if (dir === 'down') insertAt = Math.max(0, cur - 1)
    else return
  }
  applyZOrder([...rest.slice(0, insertAt), ...block, ...rest.slice(insertAt)])
}

function moveSelectionToTop() {
  reorderSelection('top')
}
function moveSelectionUp() {
  reorderSelection('up')
}
function moveSelectionDown() {
  reorderSelection('down')
}
function moveSelectionToBottom() {
  reorderSelection('bottom')
}

function startSidebarResize(ev) {
  ev.preventDefault()
  const startX = ev.clientX
  const startW = sidebarWidth.value
  const onMove = (e) => {
    const next = startW - (e.clientX - startX)
    sidebarWidth.value = Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_MIN, next))
  }
  const onUp = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

function openSelectedEdgeDialog() {
  const edge = selectedEdge.value
  if (!edge) return
  openLinkDialog({
    fromNodeId: edge.source,
    toNodeId: edge.target,
    edgeId: edge.id,
    sourceIfaceId: edge.data?.bindings?.sourceToTarget?.resourceId || null,
    targetIfaceId: edge.data?.bindings?.targetToSource?.resourceId || null,
  })
}

function attachLabel(handle, mode) {
  if (mode === 'center' || handle === 'body') return 'Center'
  if (mode === 'nearest') return `Nearest edge (${handle || 'auto'})`
  if (typeof handle === 'string' && handle.startsWith('port-')) return `Port ${handle.slice(5)}`
  if (handle) return `${handle} mid`
  return '—'
}

function canDeletePort(nodeId, portId) {
  const used = edges.value.some(
    (e) =>
      (e.source === nodeId && e.sourceHandle === portId) ||
      (e.target === nodeId && e.targetHandle === portId),
  )
  if (used) {
    toast.add({
      color: 'warning',
      title: 'Port in use',
      description: 'Move or convert links off this point before deleting it.',
    })
    return false
  }
  return true
}

function onNodeResized() {
  applyNearestHandlesToEdges()
  dirty.value = true
}

function clientToFlow(clientX, clientY) {
  const api = flowRef.value
  if (typeof api?.screenToFlowCoordinate === 'function') {
    return api.screenToFlowCoordinate({ x: clientX, y: clientY })
  }
  return { x: clientX, y: clientY }
}

function handleFlowPoint(nodeId, handleId) {
  if (!nodeId) return null
  if (handleId === 'body') {
    const node = nodes.value.find((n) => n.id === nodeId)
    if (!node) return null
    const w = node.dimensions?.width || node.width || node.data?.width || DEFAULT_NODE_W
    const h = node.dimensions?.height || node.height || node.data?.height || DEFAULT_NODE_H
    const x = node.computedPosition?.x ?? node.position?.x ?? 0
    const y = node.computedPosition?.y ?? node.position?.y ?? 0
    return { x: x + w / 2, y: y + h / 2 }
  }
  const el = document.querySelector(
    `.map-flow-shell .vue-flow__handle[data-nodeid="${CSS.escape(nodeId)}"][data-handleid="${CSS.escape(handleId || '')}"]`,
  )
  if (!el) return null
  const box = el.getBoundingClientRect()
  return clientToFlow(box.left + box.width / 2, box.top + box.height / 2)
}

/**
 * Custom HTML end grips (EdgeLabelRenderer) sit above nodes; Vue Flow's SVG
 * edge-updaters sit under the node DOM and vanish for center-attached ends.
 * Drag a grip, drop on any handle (port / side / body). Line follows pointer live.
 */
function startEdgeEndDrag(edgeId, which, ev) {
  if (!editing.value || !edgeId || (which !== 'source' && which !== 'target')) return
  if (ev?.button != null && ev.button !== 0) return
  const edge = edges.value.find((e) => e.id === edgeId)
  if (!edge) return
  const grip = ev.currentTarget
  try {
    grip?.setPointerCapture?.(ev.pointerId)
  } catch {
    /* ignore */
  }
  document.body.style.cursor = 'grabbing'
  if (grip) grip.style.pointerEvents = 'none'

  const updatePreview = (clientX, clientY) => {
    const hit = findHandleAtPoint(clientX, clientY)
    const snapped = hit ? handleFlowPoint(hit.nodeId, hit.handleId) : null
    const pt = snapped || clientToFlow(clientX, clientY)
    edgeEndDrag.value = { edgeId, which, x: pt.x, y: pt.y }
  }
  updatePreview(ev.clientX, ev.clientY)

  const onMove = (e) => {
    updatePreview(e.clientX, e.clientY)
  }

  const onUp = (e) => {
    document.body.style.cursor = ''
    if (grip) grip.style.pointerEvents = ''
    try {
      grip?.releasePointerCapture?.(e.pointerId)
    } catch {
      /* ignore */
    }
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    window.removeEventListener('pointercancel', onUp)
    edgeEndDrag.value = null

    const hit = findHandleAtPoint(e.clientX, e.clientY)
    if (!hit) {
      toast.add({
        color: 'warning',
        title: 'Drop on a connection point',
        description: 'Release over a device center, edge, or port.',
      })
      return
    }
    const connection =
      which === 'source'
        ? {
            source: hit.nodeId,
            sourceHandle: hit.handleId,
            target: edge.target,
            targetHandle: edge.targetHandle,
          }
        : {
            source: edge.source,
            sourceHandle: edge.sourceHandle,
            target: hit.nodeId,
            targetHandle: hit.handleId,
          }
    onEdgeUpdate({ edge, connection })
  }

  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onUp)
}

function findHandleAtPoint(clientX, clientY) {
  const stack = document.elementsFromPoint?.(clientX, clientY) || []
  for (const el of stack) {
    const handle = el?.closest?.('.vue-flow__handle')
    if (!handle) continue
    const nodeId = handle.getAttribute('data-nodeid')
    const handleId = handle.getAttribute('data-handleid') || 'body'
    if (nodeId) return { nodeId, handleId }
  }
  // Nearest handle within connection radius (center discs are small).
  const handles = document.querySelectorAll('.map-flow-shell .vue-flow__handle')
  let best = null
  let bestDist = 56
  for (const handle of handles) {
    const box = handle.getBoundingClientRect()
    if (!box.width && !box.height) continue
    const cx = box.left + box.width / 2
    const cy = box.top + box.height / 2
    // Body handle is 2×2; use its ::before ring (~32px) as effective radius.
    const isBody = handle.getAttribute('data-handleid') === 'body'
    const hitR = isBody ? 20 : Math.max(box.width, box.height) / 2 + 8
    const dist = Math.hypot(clientX - cx, clientY - cy)
    if (dist <= hitR && dist < bestDist) {
      bestDist = dist
      best = {
        nodeId: handle.getAttribute('data-nodeid'),
        handleId: handle.getAttribute('data-handleid') || 'body',
      }
    }
  }
  return best?.nodeId ? best : null
}

provide('mapEditor', {
  patchNode,
  getNode,
  selectNode,
  canDeletePort,
  onNodeResized,
  startEdgeEndDrag,
  // Resolved at click time (defined later in this module).
  deleteDevice: () => deleteSelectedDevice(),
  isEditing: () => editing.value,
  // Ref so edge components track live preview updates.
  edgeEndDrag,
  getEdgeEndDrag: () => edgeEndDrag.value,
})

const linkDialogTitle = computed(() => (editingEdgeId.value ? 'Edit map link' : 'New map link'))

const nodeTypes = {
  device: markRaw(MapDeviceNode),
  shape: markRaw(MapShapeNode),
}
const edgeTypes = { 'bidirectional-link': markRaw(BidirectionalLinkEdge) }

const deviceItems = computed(() =>
  devices.value.map((d) => ({
    label: d.site ? `${d.name} (${d.site})` : d.name,
    value: d.id,
  })),
)

const createForm = computed(() => ({ a: pickA.value, b: pickB.value }))
const createGuardOpen = ref(false)
const { close: closeCreateGuard } = useFormGuard(createForm, createGuardOpen, () => {
  createOpen.value = false
  editingEdgeId.value = null
  createFromDevice.value = null
  createToDevice.value = null
  pickA.value = null
  pickB.value = null
  pendingConnect.value = { sourceHandle: null, targetHandle: null }
  sourceAttach.value = 'nearest'
  targetAttach.value = 'nearest'
})

watch(createOpen, async (open) => {
  createGuardOpen.value = false
  if (!open) return
  await nextTick()
  createGuardOpen.value = true
})

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function isPhysical(iface) {
  const t = (iface.type || '').toLowerCase()
  return t !== 'virtual' && t !== 'lag'
}

function sortedIfaces(list) {
  return [...(list ?? [])].sort((a, b) => compareInterfaceName(a.name, b.name) || a.id - b.id)
}

function deviceName(id) {
  const d = devices.value.find((row) => Number(row.id) === Number(id))
  return d?.name || `device ${id}`
}

function nodeLabel(nodeId) {
  const n = nodes.value.find((row) => row.id === nodeId)
  return n?.data?.label || nodeId
}

function nodeDeviceId(nodeId) {
  const n = nodes.value.find((row) => row.id === nodeId)
  return Number(n?.data?.deviceId) || 0
}

/** Map iface id → peer label for interfaces already used on this map. */
function mapIfacePeers() {
  const peers = new Map()
  const skipId = editingEdgeId.value
  for (const e of edges.value) {
    if (skipId && e.id === skipId) continue
    const srcNode = e.source
    const dstNode = e.target
    const a = e.data?.bindings?.sourceToTarget?.resourceId
    const b = e.data?.bindings?.targetToSource?.resourceId
    if (a) {
      peers.set(Number(a), `${nodeLabel(dstNode)}${b ? ` ${ifaceNameOnDevice(nodeDeviceId(dstNode), b)}` : ''}`)
    }
    if (b) {
      peers.set(Number(b), `${nodeLabel(srcNode)}${a ? ` ${ifaceNameOnDevice(nodeDeviceId(srcNode), a)}` : ''}`)
    }
  }
  return peers
}

function ifaceNameOnDevice(deviceId, ifaceId) {
  const d = devices.value.find((row) => Number(row.id) === Number(deviceId))
  const iface = (d?.interfaces || []).find((i) => Number(i.id) === Number(ifaceId))
  if (iface?.name) return iface.name
  if (createFromDevice.value?.id === deviceId) {
    const row = (createFromDevice.value.interfaces || []).find((i) => Number(i.id) === Number(ifaceId))
    if (row?.name) return row.name
  }
  if (createToDevice.value?.id === deviceId) {
    const row = (createToDevice.value.interfaces || []).find((i) => Number(i.id) === Number(ifaceId))
    if (row?.name) return row.name
  }
  return `if ${ifaceId}`
}

function dialogPorts(device) {
  const mapPeers = mapIfacePeers()
  return sortedIfaces(device?.interfaces)
    .filter(isPhysical)
    .map((iface) => {
      const mapPeer = mapPeers.get(Number(iface.id))
      const inv = iface.connection
      // Occupied on this map → disabled (Connections-style). Inventory cables
      // stay selectable so weathermap metrics can bind real traffic ports.
      const disabled = !!mapPeer
      let connectedText = ''
      if (mapPeer) connectedText = `Connected to ${mapPeer.trim()}`
      else if (inv) {
        connectedText = `Connected to ${inv.peer_device_name} ${inv.peer_interface_name}`
      }
      return { ...iface, disabled, connectedText }
    })
}

function pickedId(deviceId) {
  return Number(deviceId) === Number(createFromDevice.value?.id) ? pickA.value : pickB.value
}

function chooseIface(deviceId, iface) {
  if (iface.disabled) return
  if (Number(deviceId) === Number(createFromDevice.value?.id)) pickA.value = iface.id
  else pickB.value = iface.id
}

function nodeBox(n) {
  const { w, h } = nodeSize(n)
  const { x, y } = absolutePosition(n)
  return {
    x,
    y,
    w,
    h,
    cx: x + w / 2,
    cy: y + h / 2,
  }
}

/** Pick left/right/top/bottom handles so the edge takes the shortest side-to-side path. */
function nearestSideHandles(sourceId, targetId) {
  const src = nodes.value.find((n) => n.id === sourceId)
  const dst = nodes.value.find((n) => n.id === targetId)
  if (!src || !dst) return { sourceHandle: 'right', targetHandle: 'left' }
  const a = nodeBox(src)
  const b = nodeBox(dst)
  const candidates = [
    { sourceHandle: 'right', targetHandle: 'left', d: dist(a.x + a.w, a.cy, b.x, b.cy) },
    { sourceHandle: 'left', targetHandle: 'right', d: dist(a.x, a.cy, b.x + b.w, b.cy) },
    { sourceHandle: 'bottom', targetHandle: 'top', d: dist(a.cx, a.y + a.h, b.cx, b.y) },
    { sourceHandle: 'top', targetHandle: 'bottom', d: dist(a.cx, a.y, b.cx, b.y + b.h) },
  ]
  candidates.sort((x, y) => x.d - y.d)
  return { sourceHandle: candidates[0].sourceHandle, targetHandle: candidates[0].targetHandle }
}

function dist(x1, y1, x2, y2) {
  const dx = x2 - x1
  const dy = y2 - y1
  return Math.hypot(dx, dy)
}

function isCustomPortHandle(handle) {
  return typeof handle === 'string' && handle.startsWith('port-')
}

function normalizeHandle(handle) {
  if (
    handle === 'left' ||
    handle === 'right' ||
    handle === 'top' ||
    handle === 'bottom' ||
    handle === 'body'
  ) {
    return handle
  }
  if (isCustomPortHandle(handle)) return handle
  return null
}

function isCenterLink(sourceHandle, targetHandle) {
  return sourceHandle === 'body' && targetHandle === 'body'
}

function isSideHandle(handle) {
  return handle === 'left' || handle === 'right' || handle === 'top' || handle === 'bottom'
}

/** Infer dialog attach value from a stored handle. */
function inferAttachFromHandle(handle) {
  if (handle === 'body') return 'center'
  if (isCustomPortHandle(handle)) return handle
  if (isSideHandle(handle)) return handle
  return 'nearest'
}

/** Persist routing mode for one end (controls auto-reroute on node move). */
function attachModeFromChoice(choice, handle) {
  if (choice === 'nearest') return 'nearest'
  if (choice === 'center' || handle === 'body') return 'center'
  return 'fixed'
}

function handleFromAttachChoice(sourceId, targetId, choice, role) {
  if (choice === 'center') return 'body'
  if (choice === 'nearest') {
    const nearest = nearestSideHandles(sourceId, targetId)
    return role === 'source' ? nearest.sourceHandle : nearest.targetHandle
  }
  return normalizeHandle(choice) || (role === 'source' ? 'right' : 'left')
}

function endShouldAutoRoute(handle, mode) {
  if (mode === 'nearest') return true
  if (mode === 'center' || mode === 'fixed') return false
  // Legacy edges without per-end mode: mid-sides auto-route; body/ports stay.
  return isSideHandle(handle) && !isCustomPortHandle(handle)
}

/** Resolve handles from preferred ids (connect drag) without whole-link forcing. */
function resolveEdgeHandles(sourceId, targetId, preferred = {}) {
  const src = normalizeHandle(preferred.sourceHandle)
  const tgt = normalizeHandle(preferred.targetHandle)
  const nearest = nearestSideHandles(sourceId, targetId)
  return {
    sourceHandle: src || nearest.sourceHandle,
    targetHandle: tgt || nearest.targetHandle,
  }
}

function applyNearestHandlesToEdges() {
  edges.value = edges.value.map((e) => {
    const nearest = nearestSideHandles(e.source, e.target)
    const srcAuto = endShouldAutoRoute(e.sourceHandle, e.data?.attachSource)
    const tgtAuto = endShouldAutoRoute(e.targetHandle, e.data?.attachTarget)
    const sourceHandle = srcAuto ? nearest.sourceHandle : e.sourceHandle
    const targetHandle = tgtAuto ? nearest.targetHandle : e.targetHandle
    const center = isCenterLink(sourceHandle, targetHandle)
    const attach = center ? 'center' : 'side'
    if (
      sourceHandle === e.sourceHandle &&
      targetHandle === e.targetHandle &&
      e.data?.attach === attach
    ) {
      return e
    }
    return {
      ...e,
      sourceHandle,
      targetHandle,
      data: { ...e.data, attach },
    }
  })
}

function attachOptions(nodeId) {
  const n = nodes.value.find((row) => row.id === nodeId)
  const items = [
    { label: 'Center', value: 'center' },
    { label: 'Nearest edge', value: 'nearest' },
    { label: 'Left mid', value: 'left' },
    { label: 'Right mid', value: 'right' },
    { label: 'Top mid', value: 'top' },
    { label: 'Bottom mid', value: 'bottom' },
  ]
  for (const p of n?.data?.ports || []) {
    const pct = Math.round(clampPortOffset(p.offset) * 100)
    items.push({
      label: `${p.side} port @ ${pct}%`,
      value: p.id,
    })
  }
  return items
}

function clampPortOffset(v) {
  const n = Number(v)
  if (Number.isNaN(n)) return 0.5
  return Math.min(0.92, Math.max(0.08, n))
}

function applyDocument(doc) {
  selectedNodeId.value = null
  selectedNodeIds.value = []
  const rawNodes = doc.nodes || []
  const parentById = new Map()
  for (const n of rawNodes) {
    const pid = typeof n.parentId === 'string' ? n.parentId.trim() : ''
    if (pid) parentById.set(n.id, pid)
  }
  // Legacy docs without zIndex: shapes under devices, stable by array order.
  let autoZ = 0
  const mapped = rawNodes.map((n, idx) => {
    const kind = n.kind === 'shape' ? 'shape' : 'device'
    const hasZ = n.zIndex !== undefined && n.zIndex !== null && Number.isFinite(Number(n.zIndex))
    const z = hasZ
      ? Number(n.zIndex)
      : kind === 'shape'
        ? ++autoZ
        : 1000 + ++autoZ + idx
    const parentNode = parentById.get(n.id) || undefined
    if (kind === 'shape') {
      const shape = normalizeShapeType(n.data?.shape)
      const defaults = defaultShapeSize(shape)
      const w = Number(n.data?.width) || defaults.width
      const h = Number(n.data?.height) || defaults.height
      const fillOpacity = coerceFillOpacity(n.data?.fillOpacity)
      return {
        id: n.id,
        type: 'shape',
        position: n.position || { x: 0, y: 0 },
        parentNode,
        draggable: editing.value,
        selectable: true,
        connectable: false,
        zIndex: z,
        width: w,
        height: h,
        style: { width: `${w}px`, height: `${h}px`, zIndex: z },
        data: {
          kind: 'shape',
          shape,
          label: n.label || n.data?.deviceName || '',
          width: w,
          height: h,
          fillColor: n.data?.fillColor || '#94a3b8',
          fillOpacity,
          strokeColor: n.data?.strokeColor || '#64748b',
          strokeStyle: n.data?.strokeStyle === 'dotted' ? 'dotted' : 'solid',
          strokeWidth: Number(n.data?.strokeWidth) || 2,
          fontFamily: n.data?.fontFamily || '',
          fontSize: Number(n.data?.fontSize) || 0,
          fontBold: !!n.data?.fontBold,
          fontItalic: !!n.data?.fontItalic,
          fontColor: n.data?.fontColor || '',
          textBgColor: n.data?.textBgColor || '',
          editing: editing.value,
          selected: false,
        },
      }
    }
    const deviceId = n.resource?.id || n.data?.deviceId || 0
    const w = Number(n.data?.width) || DEFAULT_NODE_W
    const h = Number(n.data?.height) || DEFAULT_NODE_H
    const ports = Array.isArray(n.data?.ports) ? n.data.ports : []
    return {
      id: n.id,
      type: 'device',
      position: n.position || { x: 0, y: 0 },
      parentNode,
      draggable: editing.value,
      selectable: true,
      connectable: editing.value,
      zIndex: z,
      width: w,
      height: h,
      style: { width: `${w}px`, height: `${h}px`, zIndex: z },
      data: {
        kind: 'device',
        label: n.data?.deviceName || n.label || n.id,
        deviceId,
        resource: n.resource,
        width: w,
        height: h,
        ports,
        fillColor: n.data?.fillColor || '',
        strokeColor: n.data?.strokeColor || '',
        strokeStyle: n.data?.strokeStyle === 'dotted' ? 'dotted' : 'solid',
        fontFamily: n.data?.fontFamily || '',
        fontSize: Number(n.data?.fontSize) || 0,
        fontBold: !!n.data?.fontBold,
        fontItalic: !!n.data?.fontItalic,
        fontColor: n.data?.fontColor || '',
        textBgColor: n.data?.textBgColor || '',
        editing: editing.value,
        selected: false,
        live: liveState.value?.nodes?.[n.id] || null,
      },
    }
  })
  // Drop parent links that point at missing / non-shape nodes (legacy junk).
  const byId = new Map(mapped.map((n) => [n.id, n]))
  for (const n of mapped) {
    if (!n.parentNode) continue
    const p = byId.get(n.parentNode)
    if (!p || !isShapeNode(p) || n.parentNode === n.id) {
      n.parentNode = undefined
    }
  }
  nodes.value = orderNodesParentsFirst(mapped)
  edges.value = (doc.edges || []).map((e) => {
    const handles = resolveEdgeHandles(e.source, e.target, {
      sourceHandle: e.sourceHandle,
      targetHandle: e.targetHandle,
    })
    const center = isCenterLink(handles.sourceHandle, handles.targetHandle)
    const attachSource =
      e.attachSource ||
      (handles.sourceHandle === 'body'
        ? 'center'
        : isCustomPortHandle(handles.sourceHandle)
          ? 'fixed'
          : 'nearest')
    const attachTarget =
      e.attachTarget ||
      (handles.targetHandle === 'body'
        ? 'center'
        : isCustomPortHandle(handles.targetHandle)
          ? 'fixed'
          : 'nearest')
    return {
      id: e.id,
      type: 'bidirectional-link',
      source: e.source,
      target: e.target,
      sourceHandle: handles.sourceHandle,
      targetHandle: handles.targetHandle,
      selectable: editing.value,
      updatable: editing.value,
      data: {
        label: e.label || '',
        kind: e.kind || 'bidirectional-link',
        topologyRef: e.topologyRef,
        bindings: e.bindings,
        capacityBps: e.capacityBps,
        capacityMode: e.capacityMode,
        attachSource,
        attachTarget,
        attach: center ? 'center' : 'side',
        strokeColor: e.strokeColor || '',
        strokeStyle: e.strokeStyle === 'dotted' ? 'dotted' : 'solid',
        pathType: normalizeEdgePathType(e.pathType),
        fontFamily: e.fontFamily || '',
        fontSize: Number(e.fontSize) || 0,
        fontBold: !!e.fontBold,
        fontItalic: !!e.fontItalic,
        fontColor: e.fontColor || '',
        textBgColor: e.textBgColor || '',
        editing: editing.value,
        live: liveState.value?.edges?.[e.id] || null,
      },
    }
  })
  // Re-route only ends marked nearest; center/fixed ports stay put.
  applyNearestHandlesToEdges()
}

function applyLiveOverlay(state) {
  liveState.value = state
  liveProviders.value = state?.providers || null
  const nodeLive = state?.nodes || {}
  const edgeLive = state?.edges || {}
  nodes.value = nodes.value.map((n) => ({
    ...n,
    data: {
      ...n.data,
      live: isShapeNode(n) ? null : nodeLive[n.id] || null,
      editing: editing.value,
      selected: selectedNodeIds.value.includes(n.id),
    },
  }))
  edges.value = edges.value.map((e) => ({
    ...e,
    data: { ...e.data, live: edgeLive[e.id] || null, editing: editing.value },
  }))
}

function refreshLive() {
  if (!mapId.value) return
  getMapState(mapId.value)
    .then((state) => {
      liveError.value = null
      applyLiveOverlay(state)
    })
    .catch((err) => {
      liveError.value = errMsg(err, 'Live state unavailable')
    })
}

function startLivePoll() {
  stopLivePoll()
  refreshLive()
  liveTimer = window.setInterval(refreshLive, LIVE_POLL_MS)
}

function stopLivePoll() {
  if (liveTimer != null) {
    clearInterval(liveTimer)
    liveTimer = null
  }
}

const providerBanner = computed(() => {
  const p = liveProviders.value
  if (!p) return null
  const bits = []
  if (p.prometheus && !p.prometheus.ok) {
    bits.push(p.prometheus.skipped ? 'Prometheus not configured' : `Prometheus: ${p.prometheus.error || 'error'}`)
  }
  if (p.icinga && !p.icinga.ok && !p.icinga.skipped) {
    bits.push(`Icinga: ${p.icinga.error || 'error'}`)
  }
  return bits.length ? bits.join(' · ') : null
})

function buildDocument() {
  return {
    schemaVersion: 1,
    name: name.value.trim() || mapRow.value?.name || 'Map',
    nodes: nodes.value.map((n) => {
      const parentId = n.parentNode || undefined
      if (isShapeNode(n)) {
        const shape = normalizeShapeType(n.data?.shape)
        const defaults = defaultShapeSize(shape)
        return {
          id: n.id,
          kind: 'shape',
          parentId,
          position: { x: n.position.x, y: n.position.y },
          zIndex: nodeZ(n) || undefined,
          label: n.data?.label || undefined,
          data: {
            shape,
            width: n.data?.width || defaults.width,
            height: n.data?.height || defaults.height,
            fillColor: n.data?.fillColor || undefined,
            fillOpacity: coerceFillOpacity(n.data?.fillOpacity),
            strokeColor: n.data?.strokeColor || undefined,
            strokeStyle: n.data?.strokeStyle === 'dotted' ? 'dotted' : undefined,
            strokeWidth: Number(n.data?.strokeWidth) || undefined,
            fontFamily: n.data?.fontFamily || undefined,
            fontSize: n.data?.fontSize || undefined,
            fontBold: n.data?.fontBold || undefined,
            fontItalic: n.data?.fontItalic || undefined,
            fontColor: n.data?.fontColor || undefined,
            textBgColor: n.data?.textBgColor || undefined,
          },
        }
      }
      return {
        id: n.id,
        kind: 'device',
        parentId,
        resource: n.data.resource || (n.data.deviceId ? { kind: 'device', id: n.data.deviceId } : undefined),
        position: { x: n.position.x, y: n.position.y },
        zIndex: nodeZ(n) || undefined,
        label: n.data.label,
        data: {
          deviceId: n.data.deviceId,
          deviceName: n.data.label,
          width: n.data.width || DEFAULT_NODE_W,
          height: n.data.height || DEFAULT_NODE_H,
          ports: Array.isArray(n.data.ports) ? n.data.ports : [],
          fillColor: n.data.fillColor || undefined,
          strokeColor: n.data.strokeColor || undefined,
          strokeStyle: n.data.strokeStyle === 'dotted' ? 'dotted' : undefined,
          fontFamily: n.data.fontFamily || undefined,
          fontSize: n.data.fontSize || undefined,
          fontBold: n.data.fontBold || undefined,
          fontItalic: n.data.fontItalic || undefined,
          fontColor: n.data.fontColor || undefined,
          textBgColor: n.data.textBgColor || undefined,
        },
      }
    }),
    edges: edges.value.map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      sourceHandle: e.sourceHandle || 'right',
      targetHandle: e.targetHandle || 'left',
      attachSource: e.data?.attachSource || undefined,
      attachTarget: e.data?.attachTarget || undefined,
      kind: e.data?.kind || 'bidirectional-link',
      topologyRef: e.data?.topologyRef,
      bindings: e.data?.bindings,
      capacityBps: e.data?.capacityBps,
      capacityMode: e.data?.capacityMode,
      label: e.data?.label,
      strokeColor: e.data?.strokeColor || undefined,
      strokeStyle: e.data?.strokeStyle === 'dotted' ? 'dotted' : undefined,
      pathType:
        e.data?.pathType && e.data.pathType !== 'bezier'
          ? normalizeEdgePathType(e.data.pathType)
          : undefined,
      fontFamily: e.data?.fontFamily || undefined,
      fontSize: e.data?.fontSize || undefined,
      fontBold: e.data?.fontBold || undefined,
      fontItalic: e.data?.fontItalic || undefined,
      fontColor: e.data?.fontColor || undefined,
      textBgColor: e.data?.textBgColor || undefined,
    })),
    layers: mapRow.value?.document?.layers || [
      { id: 'traffic', kind: 'utilization', enabled: true },
    ],
    viewport: mapRow.value?.document?.viewport || { x: 0, y: 0, zoom: 1 },
  }
}

function load() {
  loading.value = true
  error.value = null
  getMap(mapId.value)
    .then((row) => {
      mapRow.value = row
      name.value = row.name
      revision.value = row.current_revision
      applyDocument(row.document || {})
      dirty.value = false
      refreshLive()
    })
    .catch(() => {
      error.value = 'Failed to load map.'
    })
    .finally(() => {
      loading.value = false
    })
}

async function setMode(mode) {
  if (editing.value && mode !== 'edit' && dirty.value) {
    if (!(await confirmDiscard())) return
  }
  const query = { ...route.query }
  if (mode === 'edit') query.mode = 'edit'
  else delete query.mode
  router.replace({ query })
}

function onNodesChange(changes) {
  if (!editing.value) return
  if (changes.some((c) => c.type === 'position' && c.dragging === false)) {
    // Parent attach/detach runs on @node-drag-stop; keep edge routing here.
    applyNearestHandlesToEdges()
    dirty.value = true
  }
}

const marqueeScreenStyle = computed(() => {
  const m = marquee.value
  if (!m) return null
  const api = flowRef.value
  const toScreen = (p) => {
    if (typeof api?.flowToScreenCoordinate === 'function') {
      return api.flowToScreenCoordinate(p)
    }
    return p
  }
  const a = toScreen(m.start)
  const b = toScreen(m.end)
  const shell = document.querySelector('.map-flow-shell')?.getBoundingClientRect()
  if (!shell) return null
  const left = Math.min(a.x, b.x) - shell.left
  const top = Math.min(a.y, b.y) - shell.top
  const width = Math.abs(a.x - b.x)
  const height = Math.abs(a.y - b.y)
  return {
    left: `${left}px`,
    top: `${top}px`,
    width: `${width}px`,
    height: `${height}px`,
  }
})

function nodeFlowBounds(n) {
  const { w, h } = nodeSize(n)
  const { x, y } = absolutePosition(n)
  return { x1: x, y1: y, x2: x + w, y2: y + h }
}

/** True when node bounds `inner` are fully inside selection box `outer`. */
function rectContains(outer, inner) {
  return (
    inner.x1 >= outer.x1 &&
    inner.y1 >= outer.y1 &&
    inner.x2 <= outer.x2 &&
    inner.y2 <= outer.y2
  )
}

let marqueeConsumedClick = false

function finishMarquee() {
  const m = marquee.value
  marquee.value = null
  if (!m || !editing.value) return
  marqueeConsumedClick = true
  const x1 = Math.min(m.start.x, m.end.x)
  const y1 = Math.min(m.start.y, m.end.y)
  const x2 = Math.max(m.start.x, m.end.x)
  const y2 = Math.max(m.start.y, m.end.y)
  // Tiny drag = plain click on empty pane → clear (unless additive).
  if (x2 - x1 < 4 && y2 - y1 < 4) {
    if (!m.additive) clearCanvasSelection()
    return
  }
  const box = { x1, y1, x2, y2 }
  const hit = nodes.value.filter((n) => rectContains(box, nodeFlowBounds(n))).map((n) => n.id)
  if (m.additive) {
    const set = new Set(selectedNodeIds.value)
    for (const id of hit) set.add(id)
    applyNodeSelection([...set])
  } else {
    applyNodeSelection(hit)
  }
}

function onPanePointerDown(ev) {
  if (!editing.value || ev.button !== 0) return
  // Ignore toolbar / controls / nodes — only empty pane (and backdrop).
  const t = ev.target
  if (!(t instanceof Element)) return
  if (
    t.closest(
      '.map-canvas-toolbar, .vue-flow__node, .vue-flow__edge, .vue-flow__controls, .vue-flow__minimap, .vue-flow__handle, .map-marquee',
    )
  ) {
    return
  }
  if (!t.classList.contains('vue-flow__pane') && !t.closest('.vue-flow__pane')) {
    return
  }
  ev.preventDefault()
  const start = clientToFlow(ev.clientX, ev.clientY)
  marquee.value = {
    start,
    end: { ...start },
    additive: !!(ev.ctrlKey || ev.metaKey || ev.shiftKey),
  }
  const onMove = (e) => {
    if (!marquee.value) return
    marquee.value = {
      ...marquee.value,
      end: clientToFlow(e.clientX, e.clientY),
    }
  }
  const onUp = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    finishMarquee()
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

function onPaneClick() {
  if (marqueeConsumedClick) {
    marqueeConsumedClick = false
    return
  }
  clearCanvasSelection()
}

function addDevice() {
  const id = pickDeviceId.value
  if (!id) {
    toast.add({ color: 'error', title: 'Choose a device' })
    return
  }
  const device = devices.value.find((d) => d.id === id)
  if (!device) return
  const nodeId = `device-${id}`
  if (nodes.value.some((n) => n.id === nodeId)) {
    toast.add({ color: 'warning', title: 'Device already on the map' })
    return
  }
  const i = nodes.value.filter((n) => !isShapeNode(n)).length
  const z = nextZIndex()
  nodes.value = [
    ...nodes.value,
    {
      id: nodeId,
      type: 'device',
      position: { x: (i % 6) * 220, y: Math.floor(i / 6) * 140 },
      draggable: true,
      selectable: true,
      connectable: true,
      zIndex: z,
      width: DEFAULT_NODE_W,
      height: DEFAULT_NODE_H,
      style: { width: `${DEFAULT_NODE_W}px`, height: `${DEFAULT_NODE_H}px`, zIndex: z },
      data: {
        kind: 'device',
        label: device.name,
        deviceId: device.id,
        resource: { kind: 'device', id: device.id },
        width: DEFAULT_NODE_W,
        height: DEFAULT_NODE_H,
        ports: [],
        fillColor: '',
        strokeColor: '',
        strokeStyle: 'solid',
        editing: true,
        selected: false,
      },
    },
  ]
  dirty.value = true
  pickDeviceId.value = undefined
  selectNode(nodeId)
}

function addShape(shapeType, position = null) {
  if (!editing.value) return
  const shape = normalizeShapeType(shapeType)
  const { width, height } = defaultShapeSize(shape)
  const seq = nodes.value.filter((n) => isShapeNode(n)).length + 1
  const nodeId = `shape-${Date.now().toString(36)}-${seq}`
  const z = nextZIndex()
  let pos = position
  if (!pos || !Number.isFinite(pos.x) || !Number.isFinite(pos.y)) {
    const i = nodes.value.filter((n) => isShapeNode(n)).length
    pos = { x: 40 + (i % 4) * 40, y: 40 + (i % 4) * 40 }
  } else {
    // Place so the pointer is roughly at the shape center.
    pos = { x: pos.x - width / 2, y: pos.y - height / 2 }
  }
  nodes.value = [
    ...nodes.value,
    {
      id: nodeId,
      type: 'shape',
      position: pos,
      draggable: true,
      selectable: true,
      connectable: false,
      zIndex: z,
      width,
      height,
      style: { width: `${width}px`, height: `${height}px`, zIndex: z },
      data: {
        kind: 'shape',
        shape,
        label: '',
        width,
        height,
        fillColor: '#94a3b8',
        fillOpacity: DEFAULT_SHAPE_FILL_OPACITY,
        strokeColor: '#64748b',
        strokeStyle: 'solid',
        strokeWidth: 2,
        fontFamily: '',
        fontSize: 0,
        fontBold: false,
        fontItalic: false,
        fontColor: '',
        textBgColor: '',
        editing: true,
        selected: false,
      },
    },
  ]
  dirty.value = true
  selectNode(nodeId)
}

function onShapePaletteDragStart(ev, shape) {
  if (!editing.value) {
    ev.preventDefault()
    return
  }
  shapeDragType.value = shape
  ev.dataTransfer.effectAllowed = 'copy'
  ev.dataTransfer.setData(SHAPE_MIME, shape)
  ev.dataTransfer.setData('text/plain', shape)
}

function onShapePaletteDragEnd() {
  shapeDragType.value = null
}

function onMapDragOver(ev) {
  if (!editing.value) return
  const types = ev.dataTransfer?.types
  if (!types) return
  const list = Array.from(types)
  if (list.includes(SHAPE_MIME) || list.includes('text/plain') || shapeDragType.value) {
    ev.preventDefault()
    ev.dataTransfer.dropEffect = 'copy'
  }
}

function onMapDrop(ev) {
  if (!editing.value) return
  const raw = (
    ev.dataTransfer?.getData(SHAPE_MIME) ||
    ev.dataTransfer?.getData('text/plain') ||
    shapeDragType.value ||
    ''
  )
    .toLowerCase()
    .trim()
  if (!['rectangle', 'square', 'rounded', 'circle', 'ellipse', 'diamond'].includes(raw)) {
    shapeDragType.value = null
    return
  }
  ev.preventDefault()
  ev.stopPropagation()
  const flow = clientToFlow(ev.clientX, ev.clientY)
  addShape(raw, flow)
  shapeDragType.value = null
}

function makeLinkEdge({
  source,
  target,
  sourceIfaceId,
  targetIfaceId,
  id = null,
  sourceAttachChoice = 'nearest',
  targetAttachChoice = 'nearest',
}) {
  const bindings = {
    sourceToTarget: { resourceId: sourceIfaceId, metric: 'interface_tx_bps' },
    targetToSource: { resourceId: targetIfaceId, metric: 'interface_rx_bps' },
  }
  const srcName = ifaceNameOnDevice(nodeDeviceId(source), sourceIfaceId)
  const dstName = ifaceNameOnDevice(nodeDeviceId(target), targetIfaceId)
  const sourceHandle = handleFromAttachChoice(source, target, sourceAttachChoice, 'source')
  const targetHandle = handleFromAttachChoice(source, target, targetAttachChoice, 'target')
  const center = isCenterLink(sourceHandle, targetHandle)
  return {
    id: id || `e-${source}-${target}-${sourceIfaceId}-${targetIfaceId}-${Date.now()}`,
    type: 'bidirectional-link',
    source,
    target,
    sourceHandle,
    targetHandle,
    selectable: true,
    updatable: true,
    data: {
      label: `${srcName} ↔ ${dstName}`,
      kind: 'bidirectional-link',
      bindings,
      attachSource: attachModeFromChoice(sourceAttachChoice, sourceHandle),
      attachTarget: attachModeFromChoice(targetAttachChoice, targetHandle),
      attach: center ? 'center' : 'side',
      strokeColor: '',
      strokeStyle: 'solid',
      pathType: 'bezier',
      editing: true,
    },
  }
}

function linkAlreadyExists(source, target, sourceIfaceId, targetIfaceId, exceptEdgeId = null) {
  return edges.value.some((e) => {
    if (exceptEdgeId && e.id === exceptEdgeId) return false
    const b = e.data?.bindings || {}
    const sameEnds =
      (e.source === source && e.target === target) || (e.source === target && e.target === source)
    if (!sameEnds) return false
    const a = b.sourceToTarget?.resourceId || 0
    const c = b.targetToSource?.resourceId || 0
    return (
      (a === sourceIfaceId && c === targetIfaceId) || (a === targetIfaceId && c === sourceIfaceId)
    )
  })
}

/** Device-to-device drag — opens New link dialog (map bindings only, no inventory cable). */
function onConnect(params) {
  if (!editing.value) return
  const source = params.source
  const target = params.target
  if (!source || !target) return
  const srcNode = nodes.value.find((n) => n.id === source)
  const tgtNode = nodes.value.find((n) => n.id === target)
  if (isShapeNode(srcNode) || isShapeNode(tgtNode)) {
    toast.add({
      color: 'warning',
      title: 'Shapes are not linkable',
      description: 'Connect device nodes only. Shapes are for grouping.',
    })
    return
  }
  if (source === target) {
    toast.add({
      color: 'warning',
      title: 'Different devices',
      description: 'Drag from one device node to another.',
    })
    return
  }
  pendingConnect.value = {
    sourceHandle: params.sourceHandle || null,
    targetHandle: params.targetHandle || null,
  }
  sourceAttach.value = inferAttachFromHandle(params.sourceHandle)
  targetAttach.value = inferAttachFromHandle(params.targetHandle)
  openLinkDialog({ fromNodeId: source, toNodeId: target })
}

function onEdgeClick({ edge }) {
  if (!edge?.id) return
  // Select on canvas (shows end connector points when updatable); sidebar shows details.
  selectEdge(edge.id)
}

/** Drag a selected link’s end onto another port/center (same or other device). */
function onEdgeUpdate({ edge, connection }) {
  if (!editing.value || !edge?.id || !connection?.source || !connection?.target) return
  const srcNode = nodes.value.find((n) => n.id === connection.source)
  const tgtNode = nodes.value.find((n) => n.id === connection.target)
  if (isShapeNode(srcNode) || isShapeNode(tgtNode)) {
    toast.add({
      color: 'warning',
      title: 'Shapes are not linkable',
      description: 'Connect device nodes only.',
    })
    return
  }
  if (connection.source === connection.target) {
    toast.add({
      color: 'warning',
      title: 'Different devices',
      description: 'A link must connect two devices.',
    })
    return
  }

  const nextSource = connection.source
  const nextTarget = connection.target
  const nextSrcH = connection.sourceHandle || 'body'
  const nextTgtH = connection.targetHandle || 'body'

  const oldSrcDev = nodeDeviceId(edge.source)
  const oldTgtDev = nodeDeviceId(edge.target)
  const newSrcDev = nodeDeviceId(nextSource)
  const newTgtDev = nodeDeviceId(nextTarget)

  let sourceIface = edge.data?.bindings?.sourceToTarget?.resourceId || null
  let targetIface = edge.data?.bindings?.targetToSource?.resourceId || null
  const ifaceByDev = {
    [oldSrcDev]: sourceIface,
    [oldTgtDev]: targetIface,
  }
  sourceIface = ifaceByDev[newSrcDev] || null
  targetIface = ifaceByDev[newTgtDev] || null

  const devicesChanged = newSrcDev !== oldSrcDev || newTgtDev !== oldTgtDev

  edges.value = edges.value.map((e) => {
    if (e.id !== edge.id) return e
    const center = isCenterLink(nextSrcH, nextTgtH)
    return {
      ...e,
      source: nextSource,
      target: nextTarget,
      sourceHandle: nextSrcH,
      targetHandle: nextTgtH,
      selected: true,
      data: {
        ...e.data,
        attachSource: attachModeFromChoice(inferAttachFromHandle(nextSrcH), nextSrcH),
        attachTarget: attachModeFromChoice(inferAttachFromHandle(nextTgtH), nextTgtH),
        attach: center ? 'center' : 'side',
        bindings:
          sourceIface && targetIface
            ? {
                sourceToTarget: { resourceId: sourceIface, metric: 'interface_tx_bps' },
                targetToSource: { resourceId: targetIface, metric: 'interface_rx_bps' },
              }
            : e.data?.bindings,
        label:
          sourceIface && targetIface
            ? `${ifaceNameOnDevice(newSrcDev, sourceIface)} ↔ ${ifaceNameOnDevice(newTgtDev, targetIface)}`
            : e.data?.label,
      },
    }
  })
  selectedEdgeId.value = edge.id
  dirty.value = true

  // Canvas reattach is enough on the same devices; iface dialog only when device set changes.
  if (devicesChanged) {
    sourceAttach.value = inferAttachFromHandle(nextSrcH)
    targetAttach.value = inferAttachFromHandle(nextTgtH)
    pendingConnect.value = { sourceHandle: nextSrcH, targetHandle: nextTgtH }
    openLinkDialog({
      fromNodeId: nextSource,
      toNodeId: nextTarget,
      edgeId: edge.id,
      sourceIfaceId: sourceIface,
      targetIfaceId: targetIface,
    })
  }
}

function openLinkDialog({ fromNodeId, toNodeId, edgeId = null, sourceIfaceId = null, targetIfaceId = null }) {
  const fromId = nodeDeviceId(fromNodeId)
  const toId = nodeDeviceId(toNodeId)
  if (!fromId || !toId) {
    toast.add({ color: 'error', title: 'Devices not loaded' })
    return
  }
  editingEdgeId.value = edgeId
  createFromNode.value = fromNodeId
  createToNode.value = toNodeId
  pickA.value = sourceIfaceId
  pickB.value = targetIfaceId
  createFromDevice.value = null
  createToDevice.value = null
  if (edgeId) {
    const existing = edges.value.find((e) => e.id === edgeId)
    const srcMode = existing?.data?.attachSource
    const tgtMode = existing?.data?.attachTarget
    sourceAttach.value =
      srcMode === 'nearest'
        ? 'nearest'
        : srcMode === 'center'
          ? 'center'
          : inferAttachFromHandle(existing?.sourceHandle)
    targetAttach.value =
      tgtMode === 'nearest'
        ? 'nearest'
        : tgtMode === 'center'
          ? 'center'
          : inferAttachFromHandle(existing?.targetHandle)
  } else if (!pendingConnect.value.sourceHandle && !pendingConnect.value.targetHandle) {
    sourceAttach.value = 'nearest'
    targetAttach.value = 'nearest'
  }
  createOpen.value = true
  createLoading.value = true
  Promise.all([getConnectionPair(fromId, fromId), getConnectionPair(toId, toId)])
    .then(([a, b]) => {
      createFromDevice.value = a?.device_a || null
      createToDevice.value = b?.device_a || null
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Could not load interfaces',
        description: errMsg(err),
      })
      createOpen.value = false
      editingEdgeId.value = null
      sourceAttach.value = 'nearest'
      targetAttach.value = 'nearest'
    })
    .finally(() => {
      createLoading.value = false
    })
}

function closeCreate() {
  closeCreateGuard()
}

function saveCreate() {
  if (!pickA.value || !pickB.value) return
  const source = createFromNode.value
  const target = createToNode.value
  const exceptId = editingEdgeId.value
  if (linkAlreadyExists(source, target, pickA.value, pickB.value, exceptId)) {
    toast.add({ color: 'warning', title: 'Link already on the map' })
    return
  }
  const next = makeLinkEdge({
    source,
    target,
    sourceIfaceId: pickA.value,
    targetIfaceId: pickB.value,
    id: exceptId || undefined,
    sourceAttachChoice: sourceAttach.value || 'nearest',
    targetAttachChoice: targetAttach.value || 'nearest',
  })
  if (exceptId) {
    const prev = edges.value.find((e) => e.id === exceptId)?.data || {}
    next.data = {
      ...next.data,
      live: prev.live || null,
      strokeColor: prev.strokeColor || '',
      strokeStyle: prev.strokeStyle === 'dotted' ? 'dotted' : 'solid',
      pathType: normalizeEdgePathType(prev.pathType),
      fontFamily: prev.fontFamily || '',
      fontSize: prev.fontSize || 0,
      fontBold: !!prev.fontBold,
      fontItalic: !!prev.fontItalic,
      fontColor: prev.fontColor || '',
      textBgColor: prev.textBgColor || '',
    }
    edges.value = edges.value.map((e) => (e.id === exceptId ? next : e))
  } else {
    edges.value = [...edges.value, next]
  }
  dirty.value = true
  createGuardOpen.value = false
  createOpen.value = false
  editingEdgeId.value = null
  pickA.value = null
  pickB.value = null
  createFromDevice.value = null
  createToDevice.value = null
  pendingConnect.value = { sourceHandle: null, targetHandle: null }
  sourceAttach.value = 'nearest'
  targetAttach.value = 'nearest'
}

async function deleteLink() {
  const id = editingEdgeId.value
  if (!id || !editing.value) return
  const edge = edges.value.find((e) => e.id === id)
  const label = (edge?.data?.label || '').trim() || 'map link'
  if (!(await confirmDelete(label, 'Removes the map edge only. Inventory cables are not changed.'))) {
    return
  }
  edges.value = edges.value.filter((e) => e.id !== id)
  if (selectedEdgeId.value === id) selectedEdgeId.value = null
  dirty.value = true
  createGuardOpen.value = false
  createOpen.value = false
  editingEdgeId.value = null
  pickA.value = null
  pickB.value = null
  createFromDevice.value = null
  createToDevice.value = null
}

async function deleteSelectedLink() {
  if (!selectedEdgeId.value || !editing.value) return
  editingEdgeId.value = selectedEdgeId.value
  await deleteLink()
}

async function deleteSelectedDevice() {
  if (!editing.value || !selectedNodeIds.value.length) return
  const ids = [...selectedNodeIds.value]
  const selected = nodes.value.filter((n) => ids.includes(n.id))
  if (!selected.length) return

  if (selected.length > 1) {
    const shapeN = selected.filter((n) => isShapeNode(n)).length
    const deviceN = selected.length - shapeN
    const linkCount = edges.value.filter(
      (e) => ids.includes(e.source) || ids.includes(e.target),
    ).length
    const label = `${selected.length} objects`
    const detail = [
      deviceN ? `${deviceN} device${deviceN === 1 ? '' : 's'}` : null,
      shapeN ? `${shapeN} shape${shapeN === 1 ? '' : 's'}` : null,
      linkCount ? `${linkCount} link${linkCount === 1 ? '' : 's'}` : null,
    ]
      .filter(Boolean)
      .join(', ')
    if (
      !(await confirmDelete(
        label,
        `Removes ${detail || 'selection'} from the map. Inventory is not changed.`,
      ))
    ) {
      return
    }
    // Orphan nested children that are not themselves deleted.
    for (const id of ids) {
      for (const child of nodes.value.filter((n) => n.parentNode === id && !ids.includes(n.id))) {
        setNodeParent(child.id, null)
      }
    }
    edges.value = edges.value.filter((e) => !ids.includes(e.source) && !ids.includes(e.target))
    nodes.value = nodes.value.filter((n) => !ids.includes(n.id))
    clearCanvasSelection()
    dirty.value = true
    return
  }

  const node = selected[0]
  if (isShapeNode(node)) {
    const label = (node.data?.label || '').trim() || `${normalizeShapeType(node.data?.shape)} shape`
    const nested = childCount(node.id)
    const detail =
      nested > 0
        ? `Removes this grouping shape. ${nested} nested object${nested === 1 ? '' : 's'} stay on the map.`
        : 'Removes this grouping shape from the map.'
    if (!(await confirmDelete(label, detail))) return
    detachChildrenOf(node.id)
    nodes.value = nodes.value.filter((n) => n.id !== node.id)
    clearCanvasSelection()
    dirty.value = true
    return
  }
  const label = (node.data?.label || '').trim() || 'device'
  const linkCount = edges.value.filter((e) => e.source === node.id || e.target === node.id).length
  const detail =
    linkCount > 0
      ? `Removes this device from the map and ${linkCount} connected link${linkCount === 1 ? '' : 's'}. Inventory is not changed.`
      : 'Removes this device from the map. Inventory is not changed.'
  if (!(await confirmDelete(label, detail))) return
  const id = node.id
  edges.value = edges.value.filter((e) => e.source !== id && e.target !== id)
  nodes.value = nodes.value.filter((n) => n.id !== id)
  clearCanvasSelection()
  dirty.value = true
}

function setSelectedShapeType(value) {
  const id = selectedNodeId.value
  const node = selectedNode.value
  if (!id || !editing.value || !isShapeNode(node)) return
  const shape = normalizeShapeType(value)
  const patch = { shape }
  if (shape === 'square' || shape === 'circle') {
    const side = Math.max(Number(node.data?.width) || 180, Number(node.data?.height) || 180)
    patch.width = side
    patch.height = side
    patchNode(id, patch, { width: `${side}px`, height: `${side}px` })
    return
  }
  patchNode(id, patch)
}

function setSelectedShapeLabel(value) {
  const id = selectedNodeId.value
  if (!id || !editing.value || !selectedIsShape.value) return
  patchNode(id, { label: typeof value === 'string' ? value : '' })
}

function setSelectedFillOpacity(value) {
  const id = selectedNodeId.value
  if (!id || !editing.value || !selectedIsShape.value) return
  patchNode(id, { fillOpacity: coerceFillOpacity(value, 0) })
}

async function persist() {
  if (!editing.value || !canWrite.value) return false
  saving.value = true
  try {
    const row = await saveMap(mapId.value, {
      revision: revision.value,
      name: name.value.trim(),
      document: buildDocument(),
    })
    mapRow.value = row
    name.value = row.name
    revision.value = row.current_revision
    applyDocument(row.document || {})
    dirty.value = false
    toast.add({ color: 'success', title: 'Map saved' })
    return true
  } catch (err) {
    if (err.response?.status === 409) {
      toast.add({
        color: 'warning',
        title: 'Map conflict',
        description: 'Reload to get the saved layout. Inventory was not changed.',
      })
    } else {
      toast.add({ color: 'error', title: 'Could not save map', description: errMsg(err) })
    }
    return false
  } finally {
    saving.value = false
  }
}

// beforeunload + router leave: Save / Discard / Cancel when this map is dirty.
useUnsaved(
  () => dirty.value,
  () => {
    dirty.value = false
  },
  () => persist(),
)

watch(editing, (on) => {
  selectedNodeId.value = null
  selectedNodeIds.value = []
  selectedEdgeId.value = null
  nodes.value = nodes.value.map((n) => {
    const shape = isShapeNode(n)
    const z = nodeZ(n)
    return {
      ...n,
      draggable: on,
      selectable: true,
      connectable: on && !shape,
      selected: false,
      zIndex: z,
      style: { ...n.style, zIndex: z },
      data: { ...n.data, editing: on, selected: false },
    }
  })
  edges.value = edges.value.map((e) => ({
    ...e,
    selectable: true,
    selected: false,
    updatable: on,
    data: { ...e.data, editing: on },
  }))
})

onMounted(() => {
  getDevices({ include: 'interfaces' })
    .then((d) => {
      devices.value = d ?? []
    })
    .catch(() => {})
  load()
  startLivePoll()
})

onUnmounted(() => {
  stopLivePoll()
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
    <div class="flex flex-wrap items-center gap-2 shrink-0">
      <UButton
        icon="i-lucide-arrow-left"
        variant="ghost"
        color="neutral"
        size="sm"
        aria-label="Back to maps"
        @click="router.push('/maps')"
      />
      <InfoPopover label="About this map">
        <ul>
          <li>View mode is read-only. Edit mode needs operator or admin.</li>
          <li>Adding a device does not import inventory cables.</li>
          <li>Edit mode toolbar: add device, shapes, and arrange (z-order). Drag a shape onto the map or click to place.</li>
          <li>Multi-select: Ctrl/Cmd/Shift+click, or drag a box on empty canvas. Drag moves the group.</li>
          <li>City groups: drop objects fully inside a shape (or use Group in the sidebar). Moving the shape moves nested objects. Drag out to leave the group. Grab the shape border (fill lets clicks through so you can still connect device centers).</li>
          <li>Resize selected objects from any side or corner. Pan the map with middle mouse (or right-drag).</li>
          <li>Select a link to show end points — drag an end to reattach (iface dialog only if devices change).</li>
          <li>Right sidebar shows selection details. Save writes Factum2 DB only.</li>
        </ul>
      </InfoPopover>
      <UInput
        v-if="editing"
        v-model="name"
        class="w-56"
        @update:model-value="dirty = true"
      />
      <h4 v-else class="m-0">{{ name || 'Weathermap' }}</h4>
      <span class="text-sm text-muted">revision {{ revision }}</span>
      <div class="ms-auto flex flex-wrap gap-2">
        <UButton
          v-if="canWrite && !editing"
          label="Edit"
          size="sm"
          @click="setMode('edit')"
        />
        <UButton
          v-if="editing"
          label="View"
          size="sm"
          variant="outline"
          color="neutral"
          @click="setMode('view')"
        />
        <UButton
          v-if="editing"
          label="Save"
          size="sm"
          :loading="saving"
          :disabled="!dirty"
          @click="persist"
        />
        <UButton
          label="Reload"
          size="sm"
          variant="outline"
          color="neutral"
          @click="load"
        />
        <UButton
          label="Fit"
          size="sm"
          variant="outline"
          color="neutral"
          @click="flowRef?.fitView?.()"
        />
      </div>
    </div>

    <div v-if="providerBanner || liveError" class="text-sm text-warning shrink-0">
      {{ liveError || providerBanner }}
    </div>

    <div
      v-if="editing"
      class="map-canvas-toolbar flex flex-wrap items-center gap-2 shrink-0 rounded border border-default px-2 py-1.5"
      aria-label="Map toolbar"
    >
      <USelect v-model="pickDeviceId" :items="deviceItems" class="w-52" placeholder="Device…" />
      <UButton label="Add device" size="sm" @click="addDevice" />
      <div class="mx-1 h-6 w-px bg-default border-l border-default" />
      <button
        v-for="item in SHAPE_TYPE_ITEMS"
        :key="item.value"
        type="button"
        class="map-shape-tool flex size-8 items-center justify-center rounded-md border border-default bg-elevated text-default hover:border-primary hover:bg-primary/10"
        :class="shapeDragType === item.value ? 'border-primary ring-1 ring-primary/40' : ''"
        :title="`Drag ${item.label} onto the map (or click to place)`"
        :aria-label="`Add ${item.label}`"
        draggable="true"
        @dragstart="onShapePaletteDragStart($event, item.value)"
        @dragend="onShapePaletteDragEnd"
        @click="addShape(item.value)"
      >
        <svg
          class="size-5"
          viewBox="0 0 32 32"
          fill="currentColor"
          fill-opacity="0.25"
          stroke="currentColor"
          stroke-width="2.25"
          aria-hidden="true"
        >
          <rect v-if="item.value === 'rectangle'" x="4" y="8" width="24" height="16" />
          <rect v-else-if="item.value === 'square'" x="7" y="7" width="18" height="18" />
          <rect
            v-else-if="item.value === 'rounded'"
            x="4"
            y="8"
            width="24"
            height="16"
            rx="5"
            ry="5"
          />
          <circle v-else-if="item.value === 'circle'" cx="16" cy="16" r="9" />
          <ellipse v-else-if="item.value === 'ellipse'" cx="16" cy="16" rx="12" ry="8" />
          <polygon v-else-if="item.value === 'diamond'" points="16,4 28,16 16,28 4,16" />
        </svg>
      </button>
      <div class="mx-1 h-6 w-px bg-default border-l border-default" />
      <UButton
        size="xs"
        color="neutral"
        variant="outline"
        icon="i-lucide-chevrons-up"
        :disabled="!canReorderSelection"
        title="Bring to front"
        aria-label="Bring to front"
        @click="moveSelectionToTop"
      />
      <UButton
        size="xs"
        color="neutral"
        variant="outline"
        icon="i-lucide-chevron-up"
        :disabled="!canReorderSelection"
        title="Bring forward"
        aria-label="Bring forward"
        @click="moveSelectionUp"
      />
      <UButton
        size="xs"
        color="neutral"
        variant="outline"
        icon="i-lucide-chevron-down"
        :disabled="!canReorderSelection"
        title="Send backward"
        aria-label="Send backward"
        @click="moveSelectionDown"
      />
      <UButton
        size="xs"
        color="neutral"
        variant="outline"
        icon="i-lucide-chevrons-down"
        :disabled="!canReorderSelection"
        title="Send to back"
        aria-label="Send to back"
        @click="moveSelectionToBottom"
      />
    </div>

    <div v-if="error" class="text-error text-sm">{{ error }}</div>
    <div class="min-h-0 flex-1 flex gap-0 overflow-hidden">
      <div
        class="map-flow-shell relative min-w-0 min-h-0 flex-1 rounded border border-default overflow-hidden"
        @dragover.capture="onMapDragOver"
        @drop.capture="onMapDrop"
        @pointerdown="onPanePointerDown"
      >
        <VueFlow
          ref="flowRef"
          v-model:nodes="nodes"
          v-model:edges="edges"
          :node-types="nodeTypes"
          :edge-types="edgeTypes"
          :nodes-draggable="editing"
          :nodes-connectable="editing"
          :connection-mode="ConnectionMode.Loose"
          :connection-radius="56"
          :edges-updatable="editing"
          :edge-updater-radius="10"
          :elements-selectable="true"
          :pan-on-drag="panOnDrag"
          fit-view-on-init
          @nodes-change="onNodesChange"
          @node-drag-start="onNodeDragStart"
          @node-drag-stop="onNodeDragStop"
          @selection-drag-start="onNodeDragStart"
          @selection-drag-stop="onNodeDragStop"
          @connect="onConnect"
          @edge-click="onEdgeClick"
          @edge-update="onEdgeUpdate"
          @pane-click="onPaneClick"
        >
          <Background />
          <Controls />
        </VueFlow>
        <div
          v-if="marqueeScreenStyle"
          class="map-marquee pointer-events-none absolute z-20 border border-primary bg-primary/15"
          :style="marqueeScreenStyle"
        />
        <div v-if="loading" class="absolute inset-0 flex items-center justify-center bg-default/60">
          Loading…
        </div>
        <div
          v-else-if="!editing"
          class="absolute top-2 right-2 rounded bg-default/90 px-2 py-1 text-xs text-muted"
        >
          View only
        </div>
      </div>

      <aside
        v-if="showSidebar"
        class="relative flex shrink-0 flex-col overflow-hidden rounded border border-default bg-default"
        :style="{ width: `${sidebarWidth}px` }"
      >
        <div
          class="absolute inset-y-0 left-0 z-10 w-1.5 cursor-col-resize hover:bg-primary/30"
          title="Drag to resize sidebar"
          @pointerdown="startSidebarResize"
        />
        <div class="border-b border-default px-3 py-2 text-sm font-medium">
          {{
            selectedEdge
              ? 'Connection'
              : multiSelected
                ? `${selectedCount} selected`
                : selectedIsShape
                  ? 'Shape'
                  : selectedNode
                    ? 'Device'
                    : 'Selection'
          }}
        </div>
        <div class="min-h-0 flex-1 overflow-auto px-3 py-3 text-sm">
          <template v-if="multiSelected">
            <p class="m-0 text-xs text-muted">
              {{ selectedCount }} objects selected. Drag to move together. Use Arrange on the
              toolbar for z-order. Select one shape plus objects to nest them as a city group.
            </p>
            <div v-if="editing" class="mt-3 flex flex-col gap-2">
              <UButton
                v-if="canGroupSelection"
                block
                size="sm"
                color="neutral"
                variant="soft"
                icon="i-lucide-group"
                label="Group into shape"
                @click="groupSelectionIntoShape"
              />
              <UButton
                v-if="selectedNodeIds.some((id) => getNode(id)?.parentNode)"
                block
                size="sm"
                color="neutral"
                variant="outline"
                icon="i-lucide-ungroup"
                label="Ungroup selected"
                @click="ungroupSelected"
              />
            </div>
            <div v-if="editing" class="mt-3 grid grid-cols-2 gap-1">
              <UButton
                size="xs"
                color="neutral"
                variant="outline"
                icon="i-lucide-chevrons-up"
                label="Front"
                @click="moveSelectionToTop"
              />
              <UButton
                size="xs"
                color="neutral"
                variant="outline"
                icon="i-lucide-chevron-up"
                label="Forward"
                @click="moveSelectionUp"
              />
              <UButton
                size="xs"
                color="neutral"
                variant="outline"
                icon="i-lucide-chevron-down"
                label="Backward"
                @click="moveSelectionDown"
              />
              <UButton
                size="xs"
                color="neutral"
                variant="outline"
                icon="i-lucide-chevrons-down"
                label="Back"
                @click="moveSelectionToBottom"
              />
            </div>
            <div v-if="editing" class="mt-4 border-t border-default pt-3">
              <UButton
                block
                size="sm"
                color="error"
                variant="soft"
                icon="i-lucide-trash-2"
                :label="`Delete ${selectedCount} objects`"
                @click="deleteSelectedDevice"
              />
            </div>
          </template>

          <template v-else-if="selectedNode && selectedIsShape">
            <div class="font-medium truncate">
              {{ selectedNode.data?.label || normalizeShapeType(selectedNode.data?.shape) }}
            </div>
            <dl class="mt-2 space-y-1 text-xs text-muted">
              <div class="flex justify-between gap-2">
                <dt>Shape</dt>
                <dd>{{ normalizeShapeType(selectedNode.data?.shape) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Size</dt>
                <dd>
                  {{ Math.round(selectedNode.data?.width || DEFAULT_SHAPE_W) }}×{{
                    Math.round(selectedNode.data?.height || DEFAULT_SHAPE_H)
                  }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Z-order</dt>
                <dd>{{ nodeZ(selectedNode) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Nested</dt>
                <dd>{{ childCount(selectedNode.id) }}</dd>
              </div>
              <div v-if="selectedNode.parentNode" class="flex justify-between gap-2">
                <dt>Inside</dt>
                <dd class="truncate">{{ parentLabel(selectedNode.parentNode) }}</dd>
              </div>
            </dl>
            <div v-if="editing && selectedNode.parentNode" class="mt-3">
              <UButton
                block
                size="sm"
                color="neutral"
                variant="outline"
                icon="i-lucide-ungroup"
                label="Leave group"
                @click="setNodeParent(selectedNode.id, null)"
              />
            </div>
            <div v-if="editing" class="mt-4 space-y-3 border-t border-default pt-3">
              <UFormField label="Label">
                <UInput
                  :model-value="selectedNode.data?.label || ''"
                  placeholder="Optional group label"
                  @update:model-value="setSelectedShapeLabel"
                />
              </UFormField>
              <UFormField label="Shape">
                <USelect
                  :model-value="normalizeShapeType(selectedNode.data?.shape)"
                  :items="SHAPE_TYPE_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedShapeType"
                />
              </UFormField>
              <UFormField label="Fill color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.fillColor || ''"
                  fallback="#94a3b8"
                  @update:model-value="setSelectedNodeStyle('fillColor', $event)"
                />
              </UFormField>
              <UFormField :label="`Fill opacity (${formatFillOpacityPct(selectedNode.data?.fillOpacity)})`">
                <input
                  type="range"
                  min="0"
                  max="1"
                  step="0.05"
                  class="w-full"
                  :value="coerceFillOpacity(selectedNode.data?.fillOpacity)"
                  @input="setSelectedFillOpacity($event.target.value)"
                />
              </UFormField>
              <UFormField label="Line color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.strokeColor || ''"
                  fallback="#64748b"
                  @update:model-value="setSelectedNodeStyle('strokeColor', $event)"
                />
              </UFormField>
              <UFormField label="Line type">
                <USelect
                  :model-value="selectedNode.data?.strokeStyle === 'dotted' ? 'dotted' : 'solid'"
                  :items="[
                    { label: 'Solid', value: 'solid' },
                    { label: 'Dotted', value: 'dotted' },
                  ]"
                  class="w-full"
                  @update:model-value="setSelectedNodeStyle('strokeStyle', $event)"
                />
              </UFormField>
              <UFormField label="Font family">
                <USelect
                  :model-value="selectedNode.data?.fontFamily || ''"
                  :items="FONT_FAMILY_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedNodeFont('fontFamily', $event)"
                />
              </UFormField>
              <UFormField label="Font size">
                <USelect
                  :model-value="selectedNode.data?.fontSize || 12"
                  :items="FONT_SIZE_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedNodeFont('fontSize', $event)"
                />
              </UFormField>
              <div class="flex flex-wrap gap-2">
                <UButton
                  size="xs"
                  :variant="selectedNode.data?.fontBold ? 'solid' : 'outline'"
                  color="neutral"
                  label="Bold"
                  @click="setSelectedNodeFont('fontBold', !selectedNode.data?.fontBold)"
                />
                <UButton
                  size="xs"
                  :variant="selectedNode.data?.fontItalic ? 'solid' : 'outline'"
                  color="neutral"
                  label="Italic"
                  @click="setSelectedNodeFont('fontItalic', !selectedNode.data?.fontItalic)"
                />
              </div>
              <UFormField label="Font color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.fontColor || ''"
                  fallback="#64748b"
                  @update:model-value="setSelectedNodeFont('fontColor', $event)"
                />
              </UFormField>
              <UFormField label="Text background">
                <MapColorSwatch
                  :model-value="selectedNode.data?.textBgColor || ''"
                  fallback="#ffffff"
                  @update:model-value="setSelectedNodeFont('textBgColor', $event)"
                />
              </UFormField>
            </div>
            <div v-if="editing" class="mt-4 border-t border-default pt-3">
              <UButton
                block
                size="sm"
                color="error"
                variant="soft"
                icon="i-lucide-trash-2"
                label="Delete shape"
                @click="deleteSelectedDevice"
              />
            </div>
          </template>

          <template v-else-if="selectedNode">
            <div class="font-medium truncate">{{ selectedNode.data?.label || selectedNode.id }}</div>
            <dl class="mt-2 space-y-1 text-xs text-muted">
              <div class="flex justify-between gap-2">
                <dt>Device id</dt>
                <dd>{{ selectedNode.data?.deviceId || '—' }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Size</dt>
                <dd>
                  {{ Math.round(selectedNode.data?.width || DEFAULT_NODE_W) }}×{{
                    Math.round(selectedNode.data?.height || DEFAULT_NODE_H)
                  }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Ports</dt>
                <dd>{{ (selectedNode.data?.ports || []).length }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Status</dt>
                <dd>{{ selectedNode.data?.live?.status?.state || '—' }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>Z-order</dt>
                <dd>{{ nodeZ(selectedNode) }}</dd>
              </div>
              <div v-if="selectedNode.parentNode" class="flex justify-between gap-2">
                <dt>Group</dt>
                <dd class="truncate">{{ parentLabel(selectedNode.parentNode) }}</dd>
              </div>
            </dl>
            <div v-if="editing && selectedNode.parentNode" class="mt-3">
              <UButton
                block
                size="sm"
                color="neutral"
                variant="outline"
                icon="i-lucide-ungroup"
                label="Leave group"
                @click="setNodeParent(selectedNode.id, null)"
              />
            </div>
            <div v-if="editing" class="mt-4 space-y-3 border-t border-default pt-3">
              <UFormField label="Background color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.fillColor || ''"
                  fallback="#ffffff"
                  @update:model-value="setSelectedNodeStyle('fillColor', $event)"
                />
              </UFormField>
              <UFormField label="Line color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.strokeColor || ''"
                  fallback="#64748b"
                  @update:model-value="setSelectedNodeStyle('strokeColor', $event)"
                />
              </UFormField>
              <UFormField label="Line type">
                <USelect
                  :model-value="selectedNode.data?.strokeStyle === 'dotted' ? 'dotted' : 'solid'"
                  :items="[
                    { label: 'Filled', value: 'solid' },
                    { label: 'Dotted', value: 'dotted' },
                  ]"
                  class="w-full"
                  @update:model-value="setSelectedNodeStyle('strokeStyle', $event)"
                />
              </UFormField>
              <UFormField label="Font family">
                <USelect
                  :model-value="selectedNode.data?.fontFamily || ''"
                  :items="FONT_FAMILY_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedNodeFont('fontFamily', $event)"
                />
              </UFormField>
              <UFormField label="Font size">
                <USelect
                  :model-value="selectedNode.data?.fontSize || 12"
                  :items="FONT_SIZE_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedNodeFont('fontSize', $event)"
                />
              </UFormField>
              <div class="flex flex-wrap gap-2">
                <UButton
                  size="xs"
                  :variant="selectedNode.data?.fontBold ? 'solid' : 'outline'"
                  color="neutral"
                  label="Bold"
                  @click="setSelectedNodeFont('fontBold', !selectedNode.data?.fontBold)"
                />
                <UButton
                  size="xs"
                  :variant="selectedNode.data?.fontItalic ? 'solid' : 'outline'"
                  color="neutral"
                  label="Italic"
                  @click="setSelectedNodeFont('fontItalic', !selectedNode.data?.fontItalic)"
                />
              </div>
              <UFormField label="Font color">
                <MapColorSwatch
                  :model-value="selectedNode.data?.fontColor || ''"
                  fallback="#0f172a"
                  @update:model-value="setSelectedNodeFont('fontColor', $event)"
                />
              </UFormField>
              <UFormField label="Text background">
                <MapColorSwatch
                  :model-value="selectedNode.data?.textBgColor || ''"
                  fallback="#ffffff"
                  @update:model-value="setSelectedNodeFont('textBgColor', $event)"
                />
              </UFormField>
            </div>
            <div v-if="editing" class="mt-4 border-t border-default pt-3">
              <UButton
                block
                size="sm"
                color="error"
                variant="soft"
                icon="i-lucide-trash-2"
                label="Delete device"
                @click="deleteSelectedDevice"
              />
            </div>
          </template>

          <template v-else-if="selectedEdge">
            <div class="font-medium break-words">
              {{ selectedEdge.data?.label || selectedEdge.id }}
            </div>
            <dl class="mt-2 space-y-1 text-xs text-muted">
              <div class="flex justify-between gap-2">
                <dt>From</dt>
                <dd class="truncate">{{ nodeLabel(selectedEdge.source) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>To</dt>
                <dd class="truncate">{{ nodeLabel(selectedEdge.target) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>From attach</dt>
                <dd>
                  {{
                    attachLabel(selectedEdge.sourceHandle, selectedEdge.data?.attachSource)
                  }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt>To attach</dt>
                <dd>
                  {{
                    attachLabel(selectedEdge.targetHandle, selectedEdge.data?.attachTarget)
                  }}
                </dd>
              </div>
            </dl>
            <div v-if="editing" class="mt-4 space-y-3 border-t border-default pt-3">
              <UFormField label="Path">
                <USelect
                  :model-value="normalizeEdgePathType(selectedEdge.data?.pathType)"
                  :items="EDGE_PATH_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedEdgeStyle('pathType', $event)"
                />
              </UFormField>
              <UFormField label="Line color">
                <MapColorSwatch
                  :model-value="selectedEdge.data?.strokeColor || ''"
                  fallback="#6366f1"
                  @update:model-value="setSelectedEdgeStyle('strokeColor', $event)"
                />
              </UFormField>
              <UFormField label="Line type">
                <USelect
                  :model-value="selectedEdge.data?.strokeStyle === 'dotted' ? 'dotted' : 'solid'"
                  :items="[
                    { label: 'Filled', value: 'solid' },
                    { label: 'Dotted', value: 'dotted' },
                  ]"
                  class="w-full"
                  @update:model-value="setSelectedEdgeStyle('strokeStyle', $event)"
                />
              </UFormField>
              <UFormField label="Font family">
                <USelect
                  :model-value="selectedEdge.data?.fontFamily || ''"
                  :items="FONT_FAMILY_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedEdgeFont('fontFamily', $event)"
                />
              </UFormField>
              <UFormField label="Font size">
                <USelect
                  :model-value="selectedEdge.data?.fontSize || 12"
                  :items="FONT_SIZE_ITEMS"
                  class="w-full"
                  @update:model-value="setSelectedEdgeFont('fontSize', $event)"
                />
              </UFormField>
              <div class="flex flex-wrap gap-2">
                <UButton
                  size="xs"
                  :variant="selectedEdge.data?.fontBold ? 'solid' : 'outline'"
                  color="neutral"
                  label="Bold"
                  @click="setSelectedEdgeFont('fontBold', !selectedEdge.data?.fontBold)"
                />
                <UButton
                  size="xs"
                  :variant="selectedEdge.data?.fontItalic ? 'solid' : 'outline'"
                  color="neutral"
                  label="Italic"
                  @click="setSelectedEdgeFont('fontItalic', !selectedEdge.data?.fontItalic)"
                />
              </div>
              <UFormField label="Font color">
                <MapColorSwatch
                  :model-value="selectedEdge.data?.fontColor || ''"
                  fallback="#64748b"
                  @update:model-value="setSelectedEdgeFont('fontColor', $event)"
                />
              </UFormField>
              <UFormField label="Text background">
                <MapColorSwatch
                  :model-value="selectedEdge.data?.textBgColor || ''"
                  fallback="#ffffff"
                  @update:model-value="setSelectedEdgeFont('textBgColor', $event)"
                />
              </UFormField>
            </div>
            <p v-if="editing" class="mt-3 text-xs text-muted">
              Drag an end point on the link to reattach (works for center ends too). Interfaces
              dialog opens only if you drop onto a different device.
            </p>
            <div v-if="editing" class="mt-3 flex flex-wrap gap-2">
              <UButton size="xs" label="Edit interfaces" @click="openSelectedEdgeDialog" />
              <UButton
                size="xs"
                color="error"
                variant="soft"
                icon="i-lucide-trash-2"
                label="Delete link"
                @click="deleteSelectedLink"
              />
            </div>
          </template>

          <template v-else>
            <p class="text-xs text-muted m-0">
              Select a device, shape, or connection on the map.
            </p>
          </template>
        </div>
      </aside>
    </div>

    <UModal
      :open="createOpen"
      :dismissible="false"
      :title="linkDialogTitle"
      :ui="wideModal"
      @update:open="(v) => !v && closeCreate()"
    >
      <template #body>
        <p class="mb-3 text-sm text-muted">
          Pick one interface on each device. Set Connect at per end (center, nearest edge, or a
          port). You can also drag a link endpoint on the canvas onto another port or center.
          Map binding only — no inventory cable changes.
        </p>
        <div v-if="createLoading" class="text-sm text-muted">Loading interfaces…</div>
        <div v-else class="grid gap-4 sm:grid-cols-2">
          <div class="min-w-0">
            <div class="mb-2 truncate text-sm font-medium">
              {{ createFromDevice?.name || deviceName(createFromDevice?.id) || nodeLabel(createFromNode) }}
            </div>
            <UFormField label="Connect at" class="mb-2">
              <USelect
                v-model="sourceAttach"
                :items="attachOptions(createFromNode)"
                class="w-full"
              />
            </UFormField>
            <div class="flex max-h-72 flex-col gap-1 overflow-auto">
              <button
                v-for="iface in dialogPorts(createFromDevice)"
                :key="iface.id"
                type="button"
                class="rounded border px-2 py-1 text-left"
                :disabled="iface.disabled"
                :class="
                  iface.disabled
                    ? 'cursor-not-allowed border-transparent opacity-60'
                    : pickA === iface.id
                      ? 'border-primary bg-primary/10'
                      : 'border-transparent hover:bg-elevated'
                "
                @click="createFromDevice && chooseIface(createFromDevice.id, iface)"
              >
                <div class="font-mono text-xs">{{ iface.name }}</div>
                <div v-if="iface.description" class="truncate text-[11px] text-muted">
                  {{ iface.description }}
                </div>
                <div v-if="iface.connectedText" class="truncate text-[11px] text-muted">
                  {{ iface.connectedText }}
                </div>
              </button>
              <div v-if="createFromDevice && !dialogPorts(createFromDevice).length" class="text-xs text-muted">
                No physical interfaces.
              </div>
            </div>
          </div>
          <div class="min-w-0">
            <div class="mb-2 truncate text-sm font-medium">
              {{ createToDevice?.name || deviceName(createToDevice?.id) || nodeLabel(createToNode) }}
            </div>
            <UFormField label="Connect at" class="mb-2">
              <USelect
                v-model="targetAttach"
                :items="attachOptions(createToNode)"
                class="w-full"
              />
            </UFormField>
            <div class="flex max-h-72 flex-col gap-1 overflow-auto">
              <button
                v-for="iface in dialogPorts(createToDevice)"
                :key="iface.id"
                type="button"
                class="rounded border px-2 py-1 text-left"
                :disabled="iface.disabled"
                :class="
                  iface.disabled
                    ? 'cursor-not-allowed border-transparent opacity-60'
                    : pickB === iface.id
                      ? 'border-primary bg-primary/10'
                      : 'border-transparent hover:bg-elevated'
                "
                @click="createToDevice && chooseIface(createToDevice.id, iface)"
              >
                <div class="font-mono text-xs">{{ iface.name }}</div>
                <div v-if="iface.description" class="truncate text-[11px] text-muted">
                  {{ iface.description }}
                </div>
                <div v-if="iface.connectedText" class="truncate text-[11px] text-muted">
                  {{ iface.connectedText }}
                </div>
              </button>
              <div v-if="createToDevice && !dialogPorts(createToDevice).length" class="text-xs text-muted">
                No physical interfaces.
              </div>
            </div>
          </div>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full gap-2">
          <UButton
            v-if="editingEdgeId"
            label="Delete"
            icon="i-lucide-trash"
            color="error"
            variant="ghost"
            @click="deleteLink"
          />
          <UButton label="Cancel" variant="ghost" class="ms-auto" @click="closeCreate" />
          <UButton
            label="Save"
            :disabled="!pickA || !pickB || createLoading"
            @click="saveCreate"
          />
        </div>
      </template>
    </UModal>
  </div>
</template>

<style scoped>
/*
  Native SVG edge-updaters sit under node DOM and disappear for center-attached
  ends. End grips are HTML in BidirectionalLinkEdge (EdgeLabelRenderer).
*/
.map-flow-shell :deep(.vue-flow__edgeupdater) {
  fill: transparent;
  stroke: transparent;
  pointer-events: none;
}

/* Shape nodes draw their own SVG; strip the default Vue Flow card chrome.
   pointer-events none on the node so translucent city fills do not block
   device center-handle connects; MapShapeNode re-enables the border/grips. */
.map-flow-shell :deep(.vue-flow__node-shape) {
  background: transparent !important;
  border: none !important;
  box-shadow: none !important;
  padding: 0 !important;
  overflow: visible !important;
  pointer-events: none !important;
}
.map-flow-shell :deep(.vue-flow__node-shape .map-shape-hit) {
  pointer-events: stroke !important;
  cursor: grab;
}
.map-flow-shell :deep(.vue-flow__node-shape .map-shape-chrome) {
  pointer-events: auto !important;
}

.map-shape-tool {
  cursor: grab;
}

.map-shape-tool:active {
  cursor: grabbing;
}

.map-shape-tool svg {
  overflow: visible;
}
</style>
