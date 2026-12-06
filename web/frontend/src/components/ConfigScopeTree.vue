<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Wunderbaum } from 'wunderbaum'
import { getScopeTree } from '@/api/config'
import 'wunderbaum/dist/wunderbaum.css'
import '@/assets/wunderbaum-theme.css'

const props = defineProps({
  reloadKey: { type: Number, default: 0 },
  canWrite: { type: Boolean, default: false },
})
const emit = defineEmits(['contextmenu', 'select', 'move', 'rebind', 'dblclick'])

const el = ref(null)
let tree
let onContextMenu

function toWbNode(n, expandedKeys) {
  const node = {
    key: n.key,
    title: n.title,
    expanded: expandedKeys.has(n.key),
    type: n.type,
    ...n.data,
  }
  if (Array.isArray(n.children) && n.children.length) {
    node.children = n.children.map((c) => toWbNode(c, expandedKeys))
  } else {
    node.children = []
  }
  return node
}

function collectState() {
  const expandedKeys = new Set()
  const keys = new Set()
  let activeKey = null
  if (!tree) return { expandedKeys, keys, activeKey }
  tree.visit((node) => {
    if (!node.key) return
    keys.add(node.key)
    if (node.expanded) expandedKeys.add(node.key)
  })
  activeKey = tree.getActiveNode()?.key ?? null
  return { expandedKeys, keys, activeKey }
}

// A full reload (attach/delete) rebuilds every node as collapsed. Re-open
// parents of newly inserted nodes so the addition stays on screen.
function expandParentsOfNewNodes(nodes, previousKeys, expandedKeys, parentKey = null) {
  for (const n of nodes ?? []) {
    const isNew = previousKeys.size && !previousKeys.has(n.key)
    if (isNew && parentKey && previousKeys.has(parentKey)) {
      expandedKeys.add(parentKey)
    }
    if (Array.isArray(n.children) && n.children.length) {
      expandParentsOfNewNodes(n.children, previousKeys, expandedKeys, n.key)
    }
  }
}

function selectedPayload(node) {
  if (!node) return null
  return {
    key: node.key,
    title: node.title,
    ...node.data,
  }
}

function renderCell(e) {
  for (const col of Object.values(e.renderColInfosById ?? {})) {
    const data = e.node.data ?? {}
    if (col.id === 'kind') {
      col.elem.textContent = kindLabel(data.kind || e.node.type, e.node.title)
    }
  }
}

function isReservedFolderNode(node) {
  const kind = node.data?.kind || node.type
  if (kind !== 'folder') return false
  const name = node.title
  if (name === 'global' && !node.data?.parent_id) return true
  return name === '_catalog' || name === '_services'
}

function kindLabel(kind, name) {
  switch (kind) {
    case 'folder':
      if (name === '_catalog') return 'Catalog'
      if (name === '_services') return 'Services'
      return 'Folder'
    case 'region':
      return 'Region'
    case 'site':
      return 'Site'
    case 'location':
      return 'Location'
    case 'device':
      return 'Device'
    case 'interface':
      return 'Interface'
    case 'parameter':
      return name === 'parameters' ? 'Parameters' : 'Parameter'
    case 'resource':
      return 'Resource'
    case 'cli':
      return 'CLI'
    case 'service':
      return 'Service'
    case 'service_endpoint':
      return 'Endpoint'
    case 'service_ref':
      return 'Service'
    default:
      return kind || ''
  }
}

function destroyTree() {
  if (el.value && onContextMenu) {
    el.value.removeEventListener('contextmenu', onContextMenu)
    onContextMenu = null
  }
  if (tree) {
    tree.resizeObserver?.disconnect()
    tree = null
  }
}

function bindContextMenu() {
  if (!el.value || onContextMenu) return
  onContextMenu = (ev) => {
    ev.preventDefault()
    const node = Wunderbaum.getNode(ev)
    emit('contextmenu', {
      x: ev.clientX,
      y: ev.clientY,
      node: node ? selectedPayload(node) : null,
    })
  }
  el.value.addEventListener('contextmenu', onContextMenu)
}

function buildTree(source) {
  if (!el.value) return
  tree = new Wunderbaum({
    element: el.value,
    id: 'config-scopes',
    header: true,
    debugLevel: 0,
    rowHeightPx: 28,
    navigationModeOption: 'row',
    iconMap: {
      ...Wunderbaum.iconMaps?.bootstrap,
      expanderExpanded: '<i class="wb-expander">−</i>',
      expanderCollapsed: '<i class="wb-expander">+</i>',
      expanderLazy: '<i class="wb-expander">+</i>',
    },
    source,
    columns: [
      { id: '*', title: 'Name', width: '*' },
      { id: 'kind', title: 'Kind', width: '110px' },
    ],
    types: {
      folder: { icon: false },
      region: { icon: false },
      site: { icon: false },
      location: { icon: false },
      device: { icon: false },
      interface: { icon: false },
      parameter: { icon: false },
      resource: { icon: false },
      cli: { icon: false },
      service: { icon: false },
      service_endpoint: { icon: false },
      service_ref: { icon: false },
    },
    render: renderCell,
    activate: (e) => {
      const data = e.node.data ?? {}
      const kind = data.kind || e.node.type
      if (kind === 'service_ref' && data.canonical_id) {
        const canon = tree.findKey(String(data.canonical_id))
        if (canon) {
          canon.setActive()
          return
        }
        emit('select', {
          key: String(data.canonical_id),
          id: data.canonical_id,
          title: data.service_label,
          kind: 'service',
          service_id: data.service_row_id,
        })
        return
      }
      emit('select', selectedPayload(e.node))
    },
    dblclick: (e) => {
      if (e.info?.region === 'expander') return
      const node = e.node
      if (!node) return
      const data = node.data ?? {}
      const kind = data.kind || node.type
      if (kind !== 'device' || !data.device_id) return
      emit('dblclick', selectedPayload(node))
      return false
    },
    dnd: {
      dragStart: (e) => {
        if (!props.canWrite) return false
        const kind = e.node.data?.kind || e.node.type
        if (kind === 'interface' || kind === 'service_endpoint') return false
        if (isReservedFolderNode(e.node)) return false
        return true
      },
      dragEnter: () => ['over', 'before', 'after'],
      drop: (e) => {
        const source = e.sourceNode
        const target = e.node
        if (!source || !target) return
        const srcKind = source.data?.kind || source.type
        if (srcKind === 'service_ref') {
          const tgtKind = target.data?.kind || target.type
          if (tgtKind === 'interface' && target.data?.interface_id && target.data?.device_id) {
            emit('rebind', { ref: selectedPayload(source), target: selectedPayload(target) })
          }
          return
        }
        if (!source.data?.id) return
        const mode = e.suggestedDropMode
        let parentId
        let sortOrder = null
        if (mode === 'appendChild') {
          parentId = target.data?.id
        } else {
          parentId = target.data?.parent_id
          if (!parentId) return
          const remaining = (target.parent?.children ?? []).filter((n) => n.key !== source.key)
          const idx = remaining.findIndex((n) => n.key === target.key)
          sortOrder = mode === 'before' ? idx : idx + 1
          if (idx < 0) sortOrder = remaining.length
        }
        if (!parentId || parentId === source.data.id) return
        emit('move', { id: source.data.id, parent_id: parentId, sort_order: sortOrder })
      },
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

// Expand currently visible collapsed folders only — not their descendants.
function expandOneLevel() {
  if (!tree) return
  const toExpand = []
  tree.visit((node) => {
    if (!node.isExpandable() || node.expanded) return
    toExpand.push(node)
    return 'skip'
  })
  for (const node of toExpand) {
    node.setExpanded(true)
  }
}

// Translation CLI is edited in the Catalog dialog. The reserved _catalog
// folder only exists so those rows have a parent; it is not part of the tree.
function omitCatalog(nodes) {
  const out = []
  for (const n of nodes ?? []) {
    const kind = n.data?.kind || n.type
    if (kind === 'folder' && n.title === '_catalog') continue
    if (kind === 'cli' && n.data?.service_type_id) continue
    const next = { ...n }
    if (Array.isArray(n.children)) next.children = omitCatalog(n.children)
    out.push(next)
  }
  return out
}

function load() {
  const prev = collectState()
  return getScopeTree()
    .then((rows) => {
      const list = omitCatalog(rows ?? [])
      const expandedKeys = new Set(prev.expandedKeys)
      expandParentsOfNewNodes(list, prev.keys, expandedKeys)
      const source = list.map((n) => toWbNode(n, expandedKeys))
      if (tree) {
        return tree.load(source)
      }
      buildTree(source)
    })
    .then(() => {
      if (!prev.keys.size) expandFirstLevel()
      if (prev.activeKey) tree?.findKey(prev.activeKey)?.setActive()
    })
    .catch(() => {
      if (!tree) buildTree([])
    })
}

function filter(q) {
  if (!tree) return
  const words = (q ?? '').toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) {
    tree.clearFilter()
    return
  }
  // Keep the folders above a match, and unfold them.
  tree.filterNodes((node) => words.every((w) => (node.title ?? '').toLowerCase().includes(w)), {
    mode: 'hide',
    autoExpand: true,
  })
}

function expandAll() {
  expandOneLevel()
}

function collapseAll() {
  if (!tree) return
  // expandAll(false) only collapses the first level unless deep is set, so
  // re-expanding a parent would restore every previously expanded descendant.
  tree.expandAll(false, { deep: true })
}

function expandNode(key) {
  const node = key ? tree?.findKey(key) : null
  if (node) node.setExpanded(true)
  else expandOneLevel()
}

function collapseNode(key) {
  const node = key ? tree?.findKey(key) : null
  if (node) node.setExpanded(false)
  else collapseAll()
}

onMounted(load)
watch(
  () => props.reloadKey,
  () => {
    load()
  },
)
onBeforeUnmount(destroyTree)

defineExpose({
  filter,
  expandAll,
  expandOneLevel,
  collapseAll,
  expandNode,
  collapseNode,
  reload: load,
})
</script>

<template>
  <div ref="el" class="ipam-tree" />
</template>
