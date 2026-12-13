<script setup>
import { computed, markRaw, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { VueFlow, MarkerType, ConnectionMode } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import { getDevices } from '@/api/devices'
import { getMap, getMapState, saveMap } from '@/api/maps'
import BidirectionalLinkEdge from '@/components/maps/BidirectionalLinkEdge.vue'
import MapDeviceNode from '@/components/maps/MapDeviceNode.vue'
import { useAuthStore } from '@/stores/auth'

const LIVE_POLL_MS = 5000

defineOptions({ name: 'MapEditorPage' })

const route = useRoute()
const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()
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
const interfaces = ref([])
const pickDeviceId = ref(undefined)
const linkSourceId = ref(undefined)
const linkTargetId = ref(undefined)
const linkSourceIface = ref(undefined)
const linkTargetIface = ref(undefined)

const nodeTypes = { device: markRaw(MapDeviceNode) }
const edgeTypes = { 'bidirectional-link': markRaw(BidirectionalLinkEdge) }

const deviceItems = computed(() =>
  devices.value.map((d) => ({
    label: d.site ? `${d.name} (${d.site})` : d.name,
    value: d.id,
  })),
)

const nodeItems = computed(() =>
  nodes.value.map((n) => ({
    label: n.data?.label || n.id,
    value: n.id,
  })),
)

const sourceIfaceItems = computed(() => ifaceItemsForNode(linkSourceId.value))
const targetIfaceItems = computed(() => ifaceItemsForNode(linkTargetId.value))

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function ifaceItemsForNode(nodeId) {
  const node = nodes.value.find((n) => n.id === nodeId)
  const deviceId = node?.data?.deviceId
  if (!deviceId) return []
  return interfacesForDevice(deviceId).map((i) => ({ label: i.name, value: i.id }))
}

function indexInterfacesFromDevices(devs) {
  const rows = []
  for (const d of devs || []) {
    for (const i of d.interfaces || []) {
      rows.push({
        id: Number(i.id),
        name: i.name,
        device_id: Number(d.id),
      })
    }
  }
  return rows
}

function interfacesForDevice(deviceId) {
  const id = Number(deviceId) || 0
  if (!id) return []
  // Prefer nested interfaces on the device row (include=interfaces).
  const device = devices.value.find((d) => Number(d.id) === id)
  if (device?.interfaces?.length) {
    return device.interfaces.map((i) => ({ id: Number(i.id), name: i.name }))
  }
  return interfaces.value
    .filter((i) => Number(i.device_id) === id)
    .map((i) => ({ id: Number(i.id), name: i.name }))
}

// Vue Flow defaults to ConnectionMode.Loose, so a drag may end on either a
// source handle (id "123") or a target handle (id "in-123"). Accept both.
function parseIfaceId(handle) {
  if (handle == null || handle === '' || handle === 'out' || handle === 'in') return 0
  const raw = String(handle)
  const m = /^in-(\d+)$/.exec(raw)
  const n = Number(m ? m[1] : raw)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function handlesFromBindings(bindings) {
  const src = bindings?.sourceToTarget?.resourceId
  const dst = bindings?.targetToSource?.resourceId
  return {
    sourceHandle: src ? String(src) : 'out',
    targetHandle: dst ? `in-${dst}` : 'in',
  }
}

function applyDocument(doc) {
  nodes.value = (doc.nodes || []).map((n) => {
    const deviceId = n.resource?.id || n.data?.deviceId || 0
    return {
      id: n.id,
      type: 'device',
      position: n.position || { x: 0, y: 0 },
      draggable: editing.value,
      data: {
        label: n.data?.deviceName || n.label || n.id,
        deviceId,
        resource: n.resource,
        interfaces: interfacesForDevice(deviceId),
        live: liveState.value?.nodes?.[n.id] || null,
      },
    }
  })
  edges.value = (doc.edges || []).map((e) => {
    const handles = handlesFromBindings(e.bindings)
    return {
      id: e.id,
      type: 'bidirectional-link',
      source: e.source,
      target: e.target,
      sourceHandle: e.sourceHandle || handles.sourceHandle,
      targetHandle: e.targetHandle || handles.targetHandle,
      markerEnd: MarkerType.ArrowClosed,
      selectable: editing.value,
      updatable: false,
      data: {
        label: e.label || '',
        kind: e.kind || 'bidirectional-link',
        topologyRef: e.topologyRef,
        bindings: e.bindings,
        capacityBps: e.capacityBps,
        capacityMode: e.capacityMode,
        live: liveState.value?.edges?.[e.id] || null,
      },
    }
  })
}

function applyLiveOverlay(state) {
  liveState.value = state
  liveProviders.value = state?.providers || null
  const nodeLive = state?.nodes || {}
  const edgeLive = state?.edges || {}
  nodes.value = nodes.value.map((n) => ({
    ...n,
    data: { ...n.data, live: nodeLive[n.id] || null },
  }))
  edges.value = edges.value.map((e) => ({
    ...e,
    data: { ...e.data, live: edgeLive[e.id] || null },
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
    nodes: nodes.value.map((n) => ({
      id: n.id,
      kind: 'device',
      resource: n.data.resource || (n.data.deviceId ? { kind: 'device', id: n.data.deviceId } : undefined),
      position: { x: n.position.x, y: n.position.y },
      label: n.data.label,
      data: {
        deviceId: n.data.deviceId,
        deviceName: n.data.label,
      },
    })),
    edges: edges.value.map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      sourceHandle: e.sourceHandle,
      targetHandle: e.targetHandle,
      kind: e.data?.kind || 'bidirectional-link',
      topologyRef: e.data?.topologyRef,
      bindings: e.data?.bindings,
      capacityBps: e.data?.capacityBps,
      capacityMode: e.data?.capacityMode,
      label: e.data?.label,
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

function setMode(mode) {
  const query = { ...route.query }
  if (mode === 'edit') query.mode = 'edit'
  else delete query.mode
  router.replace({ query })
}

function onNodesChange(changes) {
  if (!editing.value) return
  if (changes.some((c) => c.type === 'position' && c.dragging === false)) {
    dirty.value = true
  }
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
  const i = nodes.value.length
  nodes.value = [
    ...nodes.value,
    {
      id: nodeId,
      type: 'device',
      position: { x: (i % 6) * 220, y: Math.floor(i / 6) * 140 },
      draggable: true,
      data: {
        label: device.name,
        deviceId: device.id,
        resource: { kind: 'device', id: device.id },
        interfaces: interfacesForDevice(device.id),
      },
    },
  ]
  dirty.value = true
  pickDeviceId.value = undefined
}

function makeLinkEdge({ source, target, sourceHandle, targetHandle, sourceIfaceId, targetIfaceId }) {
  const bindings = {}
  if (sourceIfaceId) {
    bindings.sourceToTarget = {
      resourceId: sourceIfaceId,
      metric: 'interface_tx_bps',
    }
  }
  if (targetIfaceId) {
    bindings.targetToSource = {
      resourceId: targetIfaceId,
      metric: 'interface_rx_bps',
    }
  }
  const srcLabel = ifaceName(source, sourceIfaceId)
  const dstLabel = ifaceName(target, targetIfaceId)
  const label = [srcLabel, dstLabel].filter(Boolean).join(' ↔ ')
  return {
    id: `e-${source}-${target}-${sourceIfaceId || 'x'}-${targetIfaceId || 'x'}-${Date.now()}`,
    type: 'bidirectional-link',
    source,
    target,
    sourceHandle: sourceHandle || (sourceIfaceId ? String(sourceIfaceId) : 'out'),
    targetHandle: targetHandle || (targetIfaceId ? `in-${targetIfaceId}` : 'in'),
    markerEnd: MarkerType.ArrowClosed,
    selectable: true,
    updatable: false,
    data: {
      label,
      kind: 'bidirectional-link',
      bindings: Object.keys(bindings).length ? bindings : undefined,
    },
  }
}

function ifaceName(nodeId, ifaceId) {
  if (!ifaceId) return ''
  const node = nodes.value.find((n) => n.id === nodeId)
  const row = (node?.data?.interfaces || []).find((i) => i.id === ifaceId)
  return row?.name || `if ${ifaceId}`
}

function linkAlreadyExists(source, target, sourceIfaceId, targetIfaceId) {
  return edges.value.some((e) => {
    const b = e.data?.bindings || {}
    const sameEnds =
      (e.source === source && e.target === target) || (e.source === target && e.target === source)
    if (!sameEnds) return false
    const a = b.sourceToTarget?.resourceId || 0
    const c = b.targetToSource?.resourceId || 0
    if (!sourceIfaceId && !targetIfaceId) return true
    return (
      (a === sourceIfaceId && c === targetIfaceId) || (a === targetIfaceId && c === sourceIfaceId)
    )
  })
}

/** Drag between interface handles — map presentation only; never creates inventory cables. */
function onConnect(params) {
  if (!editing.value) return
  const source = params.source
  const target = params.target
  if (!source || !target) return
  if (source === target) {
    toast.add({
      color: 'warning',
      title: 'Different devices',
      description: 'Link two interfaces on different device nodes.',
    })
    return
  }
  const sourceIfaceId = parseIfaceId(params.sourceHandle)
  const targetIfaceId = parseIfaceId(params.targetHandle)
  if (!sourceIfaceId || !targetIfaceId) {
    toast.add({
      color: 'warning',
      title: 'Connect interfaces',
      description: 'Drop on an interface handle (dot) on the other device.',
    })
    return
  }
  if (linkAlreadyExists(source, target, sourceIfaceId, targetIfaceId)) {
    toast.add({ color: 'warning', title: 'Link already on the map' })
    return
  }
  edges.value = [
    ...edges.value,
    makeLinkEdge({
      source,
      target,
      // Normalize to source/target handle ids so the edge reattaches cleanly.
      sourceHandle: String(sourceIfaceId),
      targetHandle: `in-${targetIfaceId}`,
      sourceIfaceId,
      targetIfaceId,
    }),
  ]
  dirty.value = true
}

function addLink() {
  if (!linkSourceId.value || !linkTargetId.value) {
    toast.add({ color: 'error', title: 'Choose source and target nodes' })
    return
  }
  if (linkSourceId.value === linkTargetId.value) {
    toast.add({ color: 'error', title: 'Source and target must differ' })
    return
  }
  const sourceIfaceId = linkSourceIface.value || 0
  const targetIfaceId = linkTargetIface.value || 0
  if (linkAlreadyExists(linkSourceId.value, linkTargetId.value, sourceIfaceId, targetIfaceId)) {
    toast.add({ color: 'warning', title: 'Link already on the map' })
    return
  }
  edges.value = [
    ...edges.value,
    makeLinkEdge({
      source: linkSourceId.value,
      target: linkTargetId.value,
      sourceIfaceId,
      targetIfaceId,
    }),
  ]
  dirty.value = true
  linkSourceIface.value = undefined
  linkTargetIface.value = undefined
}

function refreshNodeInterfaces() {
  nodes.value = nodes.value.map((n) => ({
    ...n,
    data: {
      ...n.data,
      interfaces: interfacesForDevice(n.data?.deviceId),
    },
  }))
}

function persist() {
  if (!editing.value || !canWrite.value) return
  saving.value = true
  const document = buildDocument()
  saveMap(mapId.value, {
    revision: revision.value,
    name: name.value.trim(),
    document,
  })
    .then((row) => {
      mapRow.value = row
      name.value = row.name
      revision.value = row.current_revision
      applyDocument(row.document || {})
      dirty.value = false
      toast.add({ color: 'success', title: 'Map saved' })
    })
    .catch((err) => {
      if (err.response?.status === 409) {
        toast.add({
          color: 'warning',
          title: 'Map conflict',
          description: 'Reload to get the saved layout. Inventory was not changed.',
        })
        return
      }
      toast.add({ color: 'error', title: 'Could not save map', description: errMsg(err) })
    })
    .finally(() => {
      saving.value = false
    })
}

watch(editing, (on) => {
  for (const n of nodes.value) {
    n.draggable = on
    n.selectable = on
  }
})

onMounted(() => {
  // include=interfaces avoids the paginated /dcim/interfaces list DTO, which
  // the editor previously treated as a bare array (handles never appeared).
  getDevices({ include: 'interfaces' })
    .then((d) => {
      devices.value = d ?? []
      interfaces.value = indexInterfacesFromDevices(devices.value)
      refreshNodeInterfaces()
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

    <div>
      <InfoPopover label="About this map">
        <ul>
          <li>View mode is read-only. Edit mode needs operator or admin.</li>
          <li>Adding a device does not import inventory cables — only edges you draw are stored.</li>
          <li>In edit mode, drag between interface handles to bind a bidirectional link.</li>
          <li>Layout and map links never create or change inventory cables.</li>
          <li>Live rates come from Prometheus (poll); status from Icinga. Stale is not down.</li>
        </ul>
      </InfoPopover>
    </div>

    <div v-if="providerBanner || liveError" class="text-sm text-warning shrink-0">
      {{ liveError || providerBanner }}
    </div>

    <div
      v-if="editing"
      class="flex flex-wrap items-end gap-3 shrink-0 rounded border border-default p-3"
    >
      <UFormField label="Add device">
        <USelect v-model="pickDeviceId" :items="deviceItems" class="w-56" />
      </UFormField>
      <UButton label="Add" size="sm" @click="addDevice" />
      <div class="w-px self-stretch bg-default" />
      <p class="text-sm text-muted self-center m-0">
        Drag interface → interface to add a map link (not an inventory cable).
      </p>
      <UFormField label="Link from">
        <USelect v-model="linkSourceId" :items="nodeItems" class="w-44" />
      </UFormField>
      <UFormField label="Source iface">
        <USelect v-model="linkSourceIface" :items="sourceIfaceItems" class="w-40" />
      </UFormField>
      <UFormField label="Link to">
        <USelect v-model="linkTargetId" :items="nodeItems" class="w-44" />
      </UFormField>
      <UFormField label="Target iface">
        <USelect v-model="linkTargetIface" :items="targetIfaceItems" class="w-40" />
      </UFormField>
      <UButton label="Add link" size="sm" @click="addLink" />
    </div>

    <div v-if="error" class="text-error text-sm">{{ error }}</div>
    <div class="min-h-0 flex-1 rounded border border-default overflow-hidden relative">
      <VueFlow
        ref="flowRef"
        v-model:nodes="nodes"
        v-model:edges="edges"
        :node-types="nodeTypes"
        :edge-types="edgeTypes"
        :nodes-draggable="editing"
        :nodes-connectable="editing"
        :connection-mode="ConnectionMode.Loose"
        :edges-updatable="false"
        :elements-selectable="editing"
        fit-view-on-init
        @nodes-change="onNodesChange"
        @connect="onConnect"
      >
        <Background />
        <Controls />
      </VueFlow>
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
  </div>
</template>
