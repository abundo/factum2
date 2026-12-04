<script setup>
import { useToast } from '@nuxt/ui/composables'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getAddresses } from '@/api/dcim'
import { updateNamespace, updatePrefix, updateVrf } from '@/api/ipam'
import IpamForestTree from '@/components/IpamForestTree.vue'
import IpamPrefixForm from '@/components/IpamPrefixForm.vue'
import PageFormBar from '@/components/PageFormBar.vue'
import { confirmDiscard, usePageForm } from '@/composables/useFormGuard'
import { useAuthStore } from '@/stores/auth'
import { kindLabel, parseCidr } from '@/utils/ipamTree'
import { compareText } from '@/utils/sort'

const authStore = useAuthStore()
const toast = useToast()

const props = defineProps({
  reloadKey: { type: Number, default: 0 },
  allowDelete: { type: Boolean, default: false },
})
const emit = defineEmits(['contextmenu', 'select', 'delete'])

const TREE_WIDTH_KEY = 'factum:ipam-tree-width'
const TREE_WIDTH_DEFAULT = 800
const TREE_WIDTH_MIN = 320
function loadTreeWidth() {
  const n = Number(localStorage.getItem(TREE_WIDTH_KEY))
  return Number.isFinite(n) && n >= TREE_WIDTH_MIN ? n : TREE_WIDTH_DEFAULT
}

const forest = ref(null)
const selected = ref(null)
const form = ref({})
const pageForm = usePageForm(form)
const saving = ref(false)
const addresses = ref([])
const addressesLoading = ref(false)
const addressesError = ref('')
const treeWidth = ref(loadTreeWidth())
const treeResizing = ref(false)
let resizeMove
let resizeUp
let addressesReq = 0

const selectedKind = computed(() => selected.value?.kind || selected.value?.type || '')
const isAllocated = computed(() => selectedKind.value === 'allocated')
const isVrf = computed(() => selectedKind.value === 'vrf')
const isNamedRow = computed(() => selectedKind.value === 'namespace' || isVrf.value)
const fieldsDisabled = computed(() => !authStore.canWrite)
const canSaveSelected = computed(
  () => authStore.canWrite && (isAllocated.value || isNamedRow.value),
)

function sourceLabel(source) {
  if (source === 'netbox') return 'NetBox'
  if (source === 'factum') return 'Factum'
  return source || ''
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  if (source === 'netbox') return 'neutral'
  return 'neutral'
}

function fillForm(node) {
  const kind = node?.kind || node?.type
  if (kind === 'allocated') {
    form.value = {
      id: node.prefix_id || node.id,
      namespace_id: node.namespace_id,
      prefix: node.title,
      description: node.description ?? '',
      status: node.status || (node.source === 'netbox' ? 'active' : ''),
      role: node.role ?? '',
      is_pool: !!node.is_pool,
      customer_id: node.customer_id || 0,
      customer_name: node.customer_name ?? '',
      comment: node.comment ?? '',
      vrf_id: node.vrf_id || 0,
      dhcp_enabled: !!node.dhcp_enabled,
      dhcp_range_start: node.dhcp_range_start ?? '',
      dhcp_range_end: node.dhcp_range_end ?? '',
      dhcp_gateway: node.dhcp_gateway ?? '',
      dhcp_dns_servers: node.dhcp_dns_servers ?? '',
    }
  } else if (kind === 'namespace' || kind === 'vrf') {
    form.value = {
      id: node.id,
      namespace_id: node.namespace_id,
      name: node.title ?? '',
      description: node.description ?? '',
      rd: node.rd ?? '',
      import_rt: node.import_rt ?? '',
      export_rt: node.export_rt ?? '',
    }
  } else {
    form.value = {}
  }
  pageForm.mark()
}

function clearAddresses() {
  addressesReq++
  addresses.value = []
  addressesError.value = ''
  addressesLoading.value = false
}

function compareAddresses(a, b) {
  const ap = parseCidr(a.address)
  const bp = parseCidr(b.address)
  if (ap && bp) {
    if (ap.family !== bp.family) return ap.family - bp.family
    if (ap.value < bp.value) return -1
    if (ap.value > bp.value) return 1
  }
  return compareText(a.address, b.address)
}

function loadAddresses(prefixId) {
  if (!prefixId) {
    clearAddresses()
    return
  }
  const req = ++addressesReq
  addressesLoading.value = true
  addressesError.value = ''
  getAddresses({ prefix_id: prefixId, limit: 500, sort: 'address' })
    .then((data) => {
      if (req !== addressesReq) return
      addresses.value = (data?.items ?? []).slice().sort(compareAddresses)
    })
    .catch((err) => {
      if (req !== addressesReq) return
      addresses.value = []
      addressesError.value = errMsg(err, 'Failed to load IP addresses.')
    })
    .finally(() => {
      if (req === addressesReq) addressesLoading.value = false
    })
}

function showAddressesFor(node) {
  const kind = node?.kind || node?.type
  if (kind !== 'allocated') {
    clearAddresses()
    return
  }
  loadAddresses(node.prefix_id || node.id)
}

async function onActivate(payload) {
  // setActive back to the current row fires this again. Leave the form as it is.
  if (selected.value?.key && payload?.key === selected.value.key) return
  if (selected.value && pageForm.dirty()) {
    if (!(await confirmDiscard())) {
      forest.value?.selectKey(selected.value.key)
      return
    }
  }
  selected.value = payload
  fillForm(payload)
  showAddressesFor(payload)
  emit('select', payload)
}

function prefixPayload(f) {
  const payload = {
    prefix: (f.prefix ?? '').trim(),
    vrf_id: Number(f.vrf_id) || 0,
    description: f.description ?? '',
  }
  if (selected.value?.source === 'netbox') {
    payload.status = (f.status ?? '').trim()
    payload.role = (f.role ?? '').trim()
    payload.is_pool = !!f.is_pool
    payload.customer_id = Number(f.customer_id) || 0
    payload.comment = f.comment ?? ''
  }
  if (authStore.dhcpEnabled) {
    payload.dhcp_enabled = !!f.dhcp_enabled
    payload.dhcp_range_start = (f.dhcp_range_start ?? '').trim()
    payload.dhcp_range_end = (f.dhcp_range_end ?? '').trim()
    payload.dhcp_gateway = (f.dhcp_gateway ?? '').trim()
    payload.dhcp_dns_servers = f.dhcp_dns_servers ?? ''
  }
  return payload
}

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function saveSelected() {
  if (!canSaveSelected.value) return
  const f = form.value
  const kind = selectedKind.value
  const revealKeys = selected.value?.key ? keyPath(selected.value.key) : []
  let req
  if (kind === 'allocated') {
    if (!f.id || !f.namespace_id) return
    req = updatePrefix(f.namespace_id, f.id, prefixPayload(f))
  } else if (kind === 'namespace') {
    const name = (f.name ?? '').trim()
    if (!f.id || !name) return
    req = updateNamespace(f.id, { name, description: f.description ?? '' })
  } else if (kind === 'vrf') {
    const name = (f.name ?? '').trim()
    if (!f.id || !f.namespace_id || !name) return
    req = updateVrf(f.namespace_id, f.id, {
      name,
      description: f.description ?? '',
      rd: f.rd ?? '',
      import_rt: f.import_rt ?? '',
      export_rt: f.export_rt ?? '',
    })
  } else {
    return
  }
  saving.value = true
  req
    .then(() => {
      pageForm.mark()
      return load(revealKeys)
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Request failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

function startResize(event) {
  event.preventDefault()
  treeResizing.value = true
  const startX = event.clientX
  const startWidth = treeWidth.value
  const parent = event.currentTarget?.parentElement
  const max = Math.max(TREE_WIDTH_MIN, Math.floor((parent?.clientWidth ?? window.innerWidth) * 0.7))
  document.body.style.cursor = 'col-resize'
  function onMove(moveEvent) {
    const next = startWidth + (moveEvent.clientX - startX)
    treeWidth.value = Math.min(max, Math.max(TREE_WIDTH_MIN, next))
  }
  function onUp() {
    treeResizing.value = false
    document.body.style.cursor = ''
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    resizeMove = null
    resizeUp = null
    localStorage.setItem(TREE_WIDTH_KEY, String(treeWidth.value))
  }
  resizeMove = onMove
  resizeUp = onUp
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

async function onForestContext(ev) {
  emit('contextmenu', { x: ev.x, y: ev.y, node: ev.node })
}

function keyPath(key) {
  return forest.value?.keyPath(key) ?? []
}

function load(revealKeys) {
  const keepKey = selected.value?.key
  const run = forest.value?.reload()
  if (!run) return Promise.resolve()
  return run
    .then(async () => {
      await forest.value?.reveal(revealKeys)
      if (!keepKey) return
      if (forest.value?.hasKey(keepKey)) {
        forest.value.selectKey(keepKey)
        return
      }
      selected.value = null
      fillForm(null)
      clearAddresses()
    })
    .catch(() => {
      forest.value?.loadRows([])
    })
}

function filter(q) {
  forest.value?.filter(q)
}

function expandAll() {
  forest.value?.expandAll()
}

function collapseAll() {
  forest.value?.collapseAll()
}

function reloadNode(key) {
  return forest.value?.reloadNode(key)
}

function expandNode(key) {
  forest.value?.expandNode(key)
}

function collapseNode(key) {
  forest.value?.collapseNode(key)
}

function selectKey(key) {
  forest.value?.selectKey(key)
}

onMounted(load)
watch(
  () => props.reloadKey,
  () => {
    load()
  },
)
onBeforeUnmount(() => {
  if (resizeMove) window.removeEventListener('mousemove', resizeMove)
  if (resizeUp) window.removeEventListener('mouseup', resizeUp)
  document.body.style.cursor = ''
})

defineExpose({
  filter,
  expandAll,
  collapseAll,
  expandNode,
  collapseNode,
  reloadNode,
  reload: load,
  keyPath,
  selectKey,
})
</script>

<template>
  <div
    class="flex min-h-0 h-full flex-1 flex-col overflow-auto lg:flex-row lg:overflow-hidden"
    :class="{ 'select-none': treeResizing }"
  >
    <div
      class="flex min-h-80 min-w-0 flex-col overflow-hidden max-lg:!w-full lg:min-h-0 lg:shrink-0"
      :style="{ width: treeWidth + 'px' }"
    >
      <IpamForestTree ref="forest" @activate="onActivate" @contextmenu="onForestContext" />
    </div>
    <div
      class="hidden lg:block w-1 shrink-0 cursor-col-resize self-stretch hover:bg-primary/30"
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize prefix tree"
      @mousedown="startResize"
    />
    <div
      class="mt-4 flex min-h-80 min-w-0 flex-1 flex-col overflow-hidden lg:mt-0 lg:min-h-0 lg:pl-3"
    >
      <div class="flex min-h-0 min-w-0 w-full flex-1 flex-col gap-3 overflow-auto">
        <div v-if="!selected" class="text-muted-color text-sm">Select a row to see details.</div>
        <template v-else>
          <PageFormBar>
            <template #title>
              <div class="truncate">
                {{ isNamedRow ? form.name || selected.title : selected.title }}
              </div>
            </template>
            <UButton v-if="canSaveSelected" label="Save" :loading="saving" @click="saveSelected" />
          </PageFormBar>
          <div>
            <div class="text-sm text-muted-color">{{ kindLabel(selectedKind) }}</div>
            <div v-if="(isVrf || isAllocated) && selected.source" class="mt-1">
              <UBadge
                :label="sourceLabel(selected.source)"
                :color="sourceBadgeColor(selected.source)"
                variant="subtle"
              />
            </div>
          </div>
          <IpamPrefixForm
            v-if="isAllocated"
            v-model="form"
            prefix-disabled
            :disabled="fieldsDisabled"
            :show-vrf="!!selected.vrf_name"
            :vrf-name="selected.vrf_name || ''"
            :show-synced="selected.source === 'netbox'"
          />
          <template v-else-if="isNamedRow">
            <div>
              <label class="block font-bold mb-2">Name</label>
              <UInput v-model="form.name" :disabled="fieldsDisabled" class="w-full" />
            </div>
            <div>
              <label class="block font-bold mb-2">Description</label>
              <UInput v-model="form.description" :disabled="fieldsDisabled" class="w-full" />
            </div>
            <template v-if="isVrf">
              <div>
                <label class="block font-bold mb-2">RD</label>
                <UInput v-model="form.rd" :disabled="fieldsDisabled" class="w-full" />
              </div>
              <div>
                <label class="block font-bold mb-2">Import route-target</label>
                <UInput v-model="form.import_rt" :disabled="fieldsDisabled" class="w-full" />
              </div>
              <div>
                <label class="block font-bold mb-2">Export route-target</label>
                <UInput v-model="form.export_rt" :disabled="fieldsDisabled" class="w-full" />
              </div>
            </template>
          </template>
          <template v-else>
            <div>
              <label class="block font-bold mb-2">Name</label>
              <UInput :model-value="selected.title" disabled class="w-full" />
            </div>
            <div v-if="selectedKind !== 'pool'">
              <label class="block font-bold mb-2">Description</label>
              <UInput :model-value="selected.description || ''" disabled class="w-full" />
            </div>
          </template>
          <div v-if="allowDelete">
            <UButton
              v-if="allowDelete"
              label="Delete"
              icon="i-lucide-trash"
              color="error"
              variant="ghost"
              @click="emit('delete')"
            />
          </div>
          <div
            v-if="isAllocated"
            class="flex min-w-0 max-w-full flex-col gap-2 border-t border-default pt-3"
          >
            <div class="text-sm font-bold">IP addresses</div>
            <div v-if="addressesLoading" class="text-sm text-muted-color">Loading…</div>
            <div v-else-if="addressesError" class="text-sm text-error">{{ addressesError }}</div>
            <div v-else-if="!addresses.length" class="text-sm text-muted-color">
              No IP addresses in this prefix.
            </div>
            <table v-else class="w-full text-sm text-left">
              <thead class="text-muted-color border-b border-default">
                <tr>
                  <th class="py-1 pr-3 font-medium">Address</th>
                  <th class="py-1 pr-3 font-medium">Device</th>
                  <th class="py-1 font-medium">Interface</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in addresses" :key="row.id" class="border-b border-default">
                  <td class="py-1 pr-3 font-mono">{{ row.address }}</td>
                  <td class="py-1 pr-3">{{ row.device_name || '—' }}</td>
                  <td class="py-1">{{ row.interface_name || '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>
