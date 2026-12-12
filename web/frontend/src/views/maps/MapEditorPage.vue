<script setup>
import { computed, markRaw, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { VueFlow, MarkerType } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import { getInterfaces } from '@/api/dcim'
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
  return interfaces.value
    .filter((i) => i.device_id === deviceId)
    .map((i) => ({ label: i.name, value: i.id }))
}

function applyDocument(doc) {
  nodes.value = (doc.nodes || []).map((n) => ({
    id: n.id,
    type: 'device',
    position: n.position || { x: 0, y: 0 },
    draggable: editing.value,
    data: {
      label: n.data?.deviceName || n.label || n.id,
      deviceId: n.resource?.id || n.data?.deviceId || 0,
      resource: n.resource,
      live: liveState.value?.nodes?.[n.id] || null,
    },
  }))
  edges.value = (doc.edges || []).map((e) => ({
    id: e.id,
    type: 'bidirectional-link',
    source: e.source,
    target: e.target,
    sourceHandle: 'out',
    targetHandle: 'in',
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
  }))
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
      },
    },
  ]
  dirty.value = true
  pickDeviceId.value = undefined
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
  const edgeId = `e-${linkSourceId.value}-${linkTargetId.value}-${Date.now()}`
  const bindings = {}
  if (linkSourceIface.value) {
    bindings.sourceToTarget = {
      resourceId: linkSourceIface.value,
      metric: 'interface_tx_bps',
    }
  }
  if (linkTargetIface.value) {
    bindings.targetToSource = {
      resourceId: linkTargetIface.value,
      metric: 'interface_rx_bps',
    }
  }
  edges.value = [
    ...edges.value,
    {
      id: edgeId,
      type: 'bidirectional-link',
      source: linkSourceId.value,
      target: linkTargetId.value,
      sourceHandle: 'out',
      targetHandle: 'in',
      markerEnd: MarkerType.ArrowClosed,
      selectable: true,
      updatable: false,
      data: {
        label: '',
        kind: 'bidirectional-link',
        bindings: Object.keys(bindings).length ? bindings : undefined,
      },
    },
  ]
  dirty.value = true
  linkSourceIface.value = undefined
  linkTargetIface.value = undefined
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
  for (const n of nodes.value) n.draggable = on
})

onMounted(() => {
  Promise.all([getDevices(), getInterfaces()])
    .then(([d, ifaces]) => {
      devices.value = d ?? []
      interfaces.value = ifaces ?? []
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
          <li>Dragging nodes and saving layout never changes cables.</li>
          <li>Live rates come from Prometheus (poll); status from Icinga. Stale is not down.</li>
          <li>Provider failure shows as error/gray — never as zero traffic.</li>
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
        :nodes-connectable="false"
        :edges-updatable="false"
        :elements-selectable="editing"
        fit-view-on-init
        @nodes-change="onNodesChange"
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
