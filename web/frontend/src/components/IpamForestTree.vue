<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Wunderbaum } from 'wunderbaum'
import { getForest } from '@/api/ipam'
import { kindLabel, nodePayload, toWbForest } from '@/utils/ipamTree'
import 'wunderbaum/dist/wunderbaum.css'
import '@/assets/wunderbaum-theme.css'

defineOptions({ name: 'IpamForestTree' })

const props = defineProps({
  treeId: { type: String, default: 'ipam' },
  autoload: { type: Boolean, default: false },
})
const emit = defineEmits(['activate', 'contextmenu'])

const COL_WIDTHS_KEY = 'factum:ipam-tree-col-widths'

const el = ref(null)
let tree
let onContextMenu
let persistColsTimer

function loadColWidths() {
  try {
    const raw = JSON.parse(localStorage.getItem(COL_WIDTHS_KEY) || 'null')
    return raw && typeof raw === 'object' ? raw : {}
  } catch {
    return {}
  }
}

function renderCell(e) {
  for (const col of Object.values(e.renderColInfosById ?? {})) {
    const data = e.node.data ?? {}
    switch (col.id) {
      case 'kind':
        col.elem.textContent = kindLabel(data.kind || e.node.type)
        break
      case 'description':
        col.elem.textContent = data.description || ''
        break
      default:
        break
    }
  }
}

function destroyTree() {
  if (el.value && onContextMenu) {
    el.value.removeEventListener('contextmenu', onContextMenu)
    onContextMenu = null
  }
  if (tree) {
    // destroy() does `element.outerHTML = element.outerHTML`, which
    // replaces the DOM node and leaves Vue's ref pointing at a detached
    // element. Only call it on unmount, when the host is going away.
    tree.resizeObserver?.disconnect()
    tree = null
  }
}

function bindContextMenu() {
  if (!el.value || onContextMenu) return
  onContextMenu = (ev) => {
    ev.preventDefault()
    const node = Wunderbaum.getNode(ev)
    if (node) node.setActive()
    emit('contextmenu', {
      event: ev,
      x: ev.clientX,
      y: ev.clientY,
      node: node ? nodePayload(node) : null,
    })
  }
  el.value.addEventListener('contextmenu', onContextMenu)
}

function persistColWidths() {
  if (!tree?.columns) return
  const widths = {}
  for (const col of tree.columns) {
    if (Number.isFinite(col.customWidthPx) && col.customWidthPx > 0) {
      widths[col.id] = Math.round(col.customWidthPx)
    }
  }
  const json = JSON.stringify(widths)
  if (json === '{}' && !localStorage.getItem(COL_WIDTHS_KEY)) return
  localStorage.setItem(COL_WIDTHS_KEY, json)
}

function schedulePersistColWidths() {
  clearTimeout(persistColsTimer)
  persistColsTimer = setTimeout(persistColWidths, 250)
}

function treeColumns() {
  const saved = loadColWidths()
  const cols = [
    { id: '*', title: 'Name', width: '320px', minWidth: '140px' },
    { id: 'kind', title: 'Kind', width: '110px', minWidth: '70px' },
    { id: 'description', title: 'Description', width: '*', minWidth: '80px' },
  ]
  for (const col of cols) {
    const n = Number(saved[col.id])
    if (Number.isFinite(n) && n > 0) col.customWidthPx = n
  }
  return cols
}

function buildTree(source) {
  if (!el.value) return
  tree = new Wunderbaum({
    element: el.value,
    id: props.treeId,
    header: true,
    debugLevel: 0,
    // Must match the painted row height. CSS-only --wb-row-outer-height
    // left the highlight 36px tall while rows were still placed 22px
    // apart, so the selection box spilled into the neighbours.
    rowHeightPx: 28,
    // Row selection only — cell/column nav paints a second highlight using
    // Wunderbaum's light defaults, which flash white in dark mode.
    navigationModeOption: 'row',
    // Built-in chevrons need Bootstrap Icons (not loaded). Use [+]/[−]
    // markup so expanders look like a classic tree control.
    iconMap: {
      ...Wunderbaum.iconMaps?.bootstrap,
      expanderExpanded: '<i class="wb-expander">−</i>',
      expanderCollapsed: '<i class="wb-expander">+</i>',
      expanderLazy: '<i class="wb-expander">+</i>',
    },
    source,
    columns: treeColumns(),
    columnsResizable: true,
    types: {
      namespace: { icon: false },
      pool: { icon: false },
      vrf: { icon: false },
      allocated: { icon: false },
    },
    lazyLoad: (e) => getForest(e.node.key).then((rows) => toWbForest(rows)),
    render: renderCell,
    update: schedulePersistColWidths,
    activate: (e) => {
      if (!e.node) return
      emit('activate', nodePayload(e.node))
    },
  })
  bindContextMenu()
}

function expandFirstLevel() {
  const nodes = tree?.root?.children ?? []
  for (const node of nodes) {
    if (!node.expanded) node.setExpanded(true)
  }
}

function walk(fn) {
  const rec = (nodes) => {
    for (const node of nodes || []) {
      fn(node)
      if (node.children?.length) rec(node.children)
    }
  }
  rec(tree?.root?.children)
}

function keyPath(key) {
  const path = []
  let node = key ? tree?.findKey(key) : null
  while (node && node.parent) {
    path.unshift(node.key)
    if (node.parent.isRootNode()) break
    node = node.parent
  }
  return path
}

async function reveal(keys) {
  expandFirstLevel()
  for (const key of keys ?? []) {
    const node = tree?.findKey(key)
    if (node) await node.setExpanded(true)
  }
}

async function loadRows(rows) {
  const source = toWbForest(rows)
  if (tree) await tree.load(source)
  else buildTree(source)
  expandFirstLevel()
}

function reload() {
  return getForest().then((rows) => loadRows(rows))
}

function filter(q) {
  if (!tree) return
  const words = (q ?? '').toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) {
    tree.clearFilter()
    return
  }
  tree.filterNodes((node) => words.every((w) => (node.title ?? '').toLowerCase().includes(w)), {
    mode: 'hide',
    autoExpand: true,
  })
}

function expandAll() {
  tree?.expandAll(true, { loadLazy: true })
}

function collapseAll() {
  tree?.expandAll(false)
}

async function reloadNode(key) {
  if (!tree || !key) {
    return reload()
  }
  const node = tree.findKey(key)
  if (!node) return reload()
  node.resetLazy()
  await node.setExpanded(true)
}

function expandNode(key) {
  const node = key ? tree?.findKey(key) : null
  if (node) node.setExpanded(true)
  else expandAll()
}

function collapseNode(key) {
  const node = key ? tree?.findKey(key) : null
  if (node) node.setExpanded(false)
  else collapseAll()
}

function selectKey(key) {
  const node = key ? tree?.findKey(key) : null
  if (node) node.setActive()
}

function hasKey(key) {
  return !!(key && tree?.findKey(key))
}

function walkPayloads(fn) {
  walk((node) => fn(nodePayload(node)))
}

async function focusAllocated(prefixId) {
  const want = Number(prefixId) || 0
  if (!want) return null
  let found = null
  walk((node) => {
    if (found) return
    const data = node.data || {}
    const kind = data.kind || node.type
    if (kind !== 'allocated') return
    const id = Number(data.prefix_id || data.id) || 0
    if (id === want) found = node
  })
  if (!found) return null
  const keys = []
  let parent = found.parent
  while (parent && !parent.isRootNode?.()) {
    keys.unshift(parent.key)
    parent = parent.parent
  }
  await reveal(keys)
  found.setActive()
  return nodePayload(found)
}

onMounted(() => {
  if (props.autoload) reload()
})

onBeforeUnmount(() => {
  clearTimeout(persistColsTimer)
  persistColWidths()
  destroyTree()
})

defineExpose({
  loadRows,
  reload,
  filter,
  expandAll,
  collapseAll,
  expandNode,
  collapseNode,
  reloadNode,
  keyPath,
  reveal,
  selectKey,
  hasKey,
  walkPayloads,
  focusAllocated,
})
</script>

<template>
  <div ref="el" class="ipam-tree min-h-0 flex-1" />
</template>
