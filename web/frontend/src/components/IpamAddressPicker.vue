<script setup>
import { useToast } from '@nuxt/ui/composables'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { createPrefix, deletePrefix, getForest, getPrefixHosts, searchForest } from '@/api/ipam'
import FormModal from '@/components/FormModal.vue'
import IpamForestTree from '@/components/IpamForestTree.vue'
import IpamPrefixForm from '@/components/IpamPrefixForm.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { allocatedAncestorKeys, filterForestByVrf } from '@/utils/ipamTree'

defineOptions({ name: 'IpamAddressPicker' })

const props = defineProps({
  // Optional VRF name. When passed (including ''), only matching IPAM
  // VRFs are listed: empty means the default VRF, otherwise exact name.
  // Omit it to show the full forest (namespaces, VRFs, and prefixes).
  vrf: { type: String, default: undefined },
})

const open = defineModel('open', { type: Boolean })
const emit = defineEmits(['select'])

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const search = ref('')
const treeLoading = ref(false)
const sourceRows = ref([])
const forest = ref(null)
const selectedPrefix = ref(null)

const hosts = ref(null)
const hostsLoading = ref(false)
const hostPage = ref(0)
const selectedCIDR = ref('')

const createOpen = ref(false)
const saving = ref(false)
const deleting = ref(false)
const form = ref(emptyPrefixForm())

let searchTimer = 0
// Set when revealPrefix clears the box itself, so the search watcher does
// not start a second load over the one reveal is about to run.
let ignoreSearch = null

function vrfConstraintActive() {
  return props.vrf !== undefined && props.vrf !== null
}

const treeEmpty = computed(() => {
  if (search.value.trim()) return 'Nothing matches the search.'
  return vrfConstraintActive() ? 'No prefixes in this VRF.' : 'No prefixes.'
})

async function showRows(rows) {
  sourceRows.value = rows ?? []
  treeLoading.value = false
  await nextTick()
  if (sourceRows.value.length) await forest.value?.loadRows(sourceRows.value)
}

async function loadTree() {
  treeLoading.value = true
  selectedPrefix.value = null
  hosts.value = null
  selectedCIDR.value = ''
  try {
    let rows = await getForest()
    if (vrfConstraintActive()) rows = filterForestByVrf(rows, props.vrf)
    await showRows(rows)
  } catch {
    await showRows([])
  }
}

async function runSearch(query) {
  treeLoading.value = true
  selectedPrefix.value = null
  hosts.value = null
  selectedCIDR.value = ''
  try {
    const vrf = vrfConstraintActive() ? props.vrf : undefined
    const rows = await searchForest(query, vrf)
    await showRows(rows)
  } catch {
    await showRows([])
  }
}

function isAllocatedKind(node) {
  return !!node && (node.kind || node.type) === 'allocated'
}

function onActivate(node) {
  selectedPrefix.value = node
  if (!isAllocatedKind(node)) {
    hosts.value = null
    selectedCIDR.value = ''
    return
  }
  selectedCIDR.value = ''
  hostPage.value = 0
  loadHosts()
}

function loadHosts() {
  const node = selectedPrefix.value
  const id = node?.prefix_id || node?.id
  if (!id) return
  hostsLoading.value = true
  getPrefixHosts(id, hostPage.value)
    .then((data) => {
      hosts.value = data
      hostPage.value = data.page ?? 0
    })
    .catch(() => {
      hosts.value = null
    })
    .finally(() => {
      hostsLoading.value = false
    })
}

function prevPage() {
  if (!hosts.value || hosts.value.page <= 0) return
  hostPage.value = hosts.value.page - 1
  loadHosts()
}

function nextPage() {
  if (!hosts.value || hosts.value.page + 1 >= hosts.value.page_count) return
  hostPage.value = hosts.value.page + 1
  loadHosts()
}

function hostClass(cell) {
  if (cell.allocated) return 'bg-red-600 text-white cursor-not-allowed'
  if (selectedCIDR.value === cell.cidr) return 'bg-green-700 text-white ring-2 ring-white'
  return 'bg-green-600 text-white hover:bg-green-500 cursor-pointer'
}

function pickedVrf() {
  const name = String(hosts.value?.vrf_name || selectedPrefix.value?.vrf_name || '').trim()
  if (!name || name.toLowerCase() === 'default') return ''
  return name
}

function pickHost(cell) {
  if (cell.allocated) return
  selectedCIDR.value = cell.cidr
  emit('select', {
    address: cell.cidr,
    vrf: pickedVrf(),
    prefix_id: hosts.value?.prefix_id || selectedPrefix.value?.prefix_id,
    prefix: hosts.value?.prefix || selectedPrefix.value?.title,
  })
  open.value = false
}

function lastOctet(addr) {
  if (!addr) return ''
  if (addr.includes('.')) {
    const parts = addr.split('.')
    return parts[parts.length - 1]
  }
  const parts = addr.split(':')
  return parts[parts.length - 1] || '0'
}

function emptyPrefixForm() {
  return {
    namespace_id: 0,
    vrf_id: 0,
    prefix: '',
    description: '',
    netbox: false,
    status: '',
    role: '',
    is_pool: false,
    customer_id: 0,
    comment: '',
    vrf_name: '',
    parent_title: '',
    parent_kind: '',
    dhcp_enabled: false,
    dhcp_range_start: '',
    dhcp_range_end: '',
    dhcp_gateway: '',
    dhcp_dns_servers: '',
  }
}

function errMsg(err, fallback) {
  return err?.response?.data?.error || fallback
}

function nodeKind(node) {
  return node?.kind || node?.type || ''
}

function isAllocatedNode(node) {
  return nodeKind(node) === 'allocated'
}

const canDeletePrefix = computed(() => authStore.canWrite && isAllocatedNode(selectedPrefix.value))

function walkLoaded(fn) {
  forest.value?.walkPayloads(fn)
}

function hasAllocated(prefixId) {
  const want = Number(prefixId) || 0
  if (!want) return false
  let found = false
  walkLoaded((node) => {
    if (found || !isAllocatedNode(node)) return
    const id = Number(node.prefix_id || node.id) || 0
    if (id === want) found = true
  })
  return found
}

// parseCIDR returns { family, ip, bits } or null. IPv4 ip is a uint32.
// IPv6 ip is a bigint. The address is not masked.
function parseCIDR(raw) {
  const s = String(raw || '').trim()
  const slash = s.lastIndexOf('/')
  if (slash <= 0) return null
  const addr = s.slice(0, slash)
  const bits = Number(s.slice(slash + 1))
  if (!Number.isInteger(bits)) return null
  if (addr.includes('.')) {
    const parts = addr.split('.')
    if (parts.length !== 4) return null
    const nums = parts.map((p) => Number(p))
    if (nums.some((n) => !Number.isInteger(n) || n < 0 || n > 255)) return null
    if (bits < 0 || bits > 32) return null
    const ip = ((nums[0] << 24) | (nums[1] << 16) | (nums[2] << 8) | nums[3]) >>> 0
    return { family: 4, ip, bits }
  }
  if (bits < 0 || bits > 128 || addr.includes('.')) return null
  const ip = parseIPv6(addr)
  if (ip == null) return null
  return { family: 6, ip, bits }
}

function parseIPv6(addr) {
  const halves = addr.split('::')
  if (halves.length > 2) return null
  const parseGroups = (part) => (part ? part.split(':') : [])
  const left = parseGroups(halves[0])
  const right = halves.length === 2 ? parseGroups(halves[1]) : []
  if (left.some((g) => !g) || right.some((g) => !g)) return null
  const missing = 8 - left.length - right.length
  if (halves.length === 1 && missing !== 0) return null
  // "::" must replace at least one group.
  if (halves.length === 2 && missing < 1) return null
  const groups = halves.length === 2 ? [...left, ...Array(missing).fill('0'), ...right] : left
  if (groups.length !== 8) return null
  let ip = 0n
  for (const g of groups) {
    if (!/^[0-9a-fA-F]{1,4}$/.test(g)) return null
    ip = (ip << 16n) + BigInt(parseInt(g, 16))
  }
  return ip
}

function containsCIDR(parent, child) {
  if (!parent || !child || parent.family !== child.family || child.bits < parent.bits) return false
  if (parent.family === 4) {
    const mask = parent.bits === 0 ? 0 : (~0 << (32 - parent.bits)) >>> 0
    return (child.ip & mask) >>> 0 === (parent.ip & mask) >>> 0
  }
  const host = 128n - BigInt(parent.bits)
  const mask = parent.bits === 0 ? 0n : ((1n << BigInt(parent.bits)) - 1n) << host
  return (child.ip & mask) === (parent.ip & mask)
}

function longestCover(candidate) {
  let best = null
  let bestBits = -1
  walkLoaded((node) => {
    if (!isAllocatedNode(node)) return
    const parsed = parseCIDR(node.title)
    if (!parsed || parsed.bits <= bestBits) return
    if (parsed.bits >= candidate.bits) return
    if (!containsCIDR(parsed, candidate)) return
    best = node
    bestBits = parsed.bits
  })
  return best
}

function findExactPrefix(title) {
  const want = title.trim().toLowerCase()
  if (!want) return null
  let found = null
  walkLoaded((node) => {
    if (found || !isAllocatedNode(node)) return
    if ((node.title || '').trim().toLowerCase() === want) found = node
  })
  return found
}

// createAnchor is the row the operator right-clicked. It stays the parent
// for the whole dialog, including when the typed CIDR also sits inside
// some other visible prefix.
const createAnchor = ref(null)
const menuHost = ref(null)
const menu = ref({ open: false, x: 0, y: 0, node: null })

const menuItems = computed(() => {
  const node = menu.value.node
  if (!menu.value.open || !node || !authStore.canWrite) return []
  const kind = nodeKind(node)
  if (kind === 'namespace' || kind === 'vrf') {
    return [{ id: 'create', label: 'Create prefix' }]
  }
  if (kind === 'allocated') {
    return [
      { id: 'create', label: 'Create prefix' },
      { id: 'delete', label: 'Delete prefix', danger: true },
    ]
  }
  return []
})

function closeMenu() {
  if (!menu.value.open) return
  menu.value = { ...menu.value, open: false }
}

function onDocClick() {
  closeMenu()
}

function onTreeMenu({ event, node }) {
  const kind = nodeKind(node)
  if (!authStore.canWrite) return
  if (kind !== 'namespace' && kind !== 'vrf' && kind !== 'allocated') return
  if (kind === 'allocated') {
    selectedPrefix.value = node
    selectedCIDR.value = ''
    hostPage.value = 0
    loadHosts()
  } else {
    selectedPrefix.value = node
    hosts.value = null
    selectedCIDR.value = ''
  }
  const host = event.target?.closest?.('[role="dialog"]')
  if (!host) return
  menuHost.value = host
  const rect = host.getBoundingClientRect()
  const width = 200
  const height = kind === 'allocated' ? 88 : 48
  const x = Math.max(8, Math.min(event.clientX - rect.left, rect.width - width - 8))
  const y = Math.max(8, Math.min(event.clientY - rect.top, rect.height - height - 8))
  menu.value = { open: true, x, y, node }
}

function runMenu(id) {
  const node = menu.value.node
  closeMenu()
  if (!node) return
  if (id === 'create') openCreate(node)
  if (id === 'delete') removePrefix(node)
}

// Parent for a new prefix. A right-clicked row, or the selected namespace,
// VRF, or prefix, wins over a containing prefix found from the typed CIDR.
function resolveContext(candidateRaw) {
  if (createAnchor.value) return createAnchor.value
  const sel = selectedPrefix.value
  const sk = nodeKind(sel)
  if (sk === 'namespace' || sk === 'vrf' || sk === 'allocated') return sel
  const parsed = parseCIDR(candidateRaw)
  if (parsed) {
    const cover = longestCover(parsed)
    if (cover) return cover
  }
  return findExactPrefix(search.value)
}

function vrfNameOf(node) {
  if (!node) return ''
  if (nodeKind(node) === 'vrf') return node.is_default ? '' : node.title || ''
  return node.vrf_name || ''
}

function isNetboxContext(node) {
  if (!node) return false
  if (nodeKind(node) === 'namespace' && node.title === 'Netbox') return true
  return node.source === 'netbox'
}

function applyContext() {
  const node = resolveContext(form.value.prefix)
  const kind = nodeKind(node)
  let vrfId = 0
  let nsId = Number(node?.namespace_id) || 0
  if (kind === 'vrf') vrfId = node.vrf_id || node.id || 0
  else if (kind === 'allocated') vrfId = node.vrf_id || 0
  else if (kind === 'namespace') nsId = Number(node.namespace_id || node.id) || 0
  const netbox = isNetboxContext(node)
  const typed = parseCIDR(form.value.prefix)
  const parent = kind === 'allocated' ? parseCIDR(node?.title) : null
  const inside = parent && typed && typed.bits > parent.bits && containsCIDR(parent, typed)
  form.value.namespace_id = nsId
  form.value.vrf_id = vrfId
  form.value.netbox = netbox
  form.value.vrf_name = kind === 'namespace' ? 'default' : vrfNameOf(node)
  form.value.parent_kind = kind === 'namespace' || inside ? kind : ''
  form.value.parent_title = kind === 'namespace' ? node.title : inside ? node.title : ''
  if (netbox && !form.value.status) form.value.status = 'active'
}

function openCreate(node = null) {
  createAnchor.value = node
  const q = search.value.trim()
  form.value = emptyPrefixForm()
  if (parseCIDR(q) && q !== (node?.title || '').trim()) form.value.prefix = q
  applyContext()
  createOpen.value = true
}

function prefixPayload(f) {
  const payload = {
    prefix: (f.prefix ?? '').trim(),
    vrf_id: Number(f.vrf_id) || 0,
    description: f.description ?? '',
  }
  if (f.netbox) {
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

async function revealPrefix(prefixId, prefixText) {
  window.clearTimeout(searchTimer)
  // A search result drops every non-matching sibling. Clear it and show
  // the whole forest, then expand down to the prefix.
  if (search.value) {
    ignoreSearch = ''
    search.value = ''
  }
  await loadTree()
  if (!hasAllocated(prefixId) && prefixText) {
    try {
      const vrf = vrfConstraintActive() ? props.vrf : undefined
      const rows = await searchForest(prefixText, vrf)
      const keys = allocatedAncestorKeys(rows, prefixId)
      if (keys.length) await forest.value?.reveal(keys)
    } catch {
      // The full tree is already on screen.
    }
  }
  const node = await forest.value?.focusAllocated(prefixId)
  if (!node) return
  selectedPrefix.value = node
  selectedCIDR.value = ''
  hostPage.value = 0
  loadHosts()
}

async function savePrefix() {
  applyContext()
  const f = form.value
  const text = (f.prefix ?? '').trim()
  if (!text) {
    toast.add({ color: 'error', title: 'Prefix is required' })
    return
  }
  saving.value = true
  try {
    const row = await createPrefix(f.namespace_id || 0, prefixPayload(f))
    createOpen.value = false
    await revealPrefix(row.id, row.prefix || text)
  } catch (err) {
    toast.add({
      color: 'error',
      title: 'Could not create prefix',
      description: errMsg(err, 'Request failed.'),
    })
  } finally {
    saving.value = false
  }
}

async function removePrefix(node = selectedPrefix.value) {
  if (!isAllocatedNode(node) || deleting.value) return
  const id = Number(node.prefix_id || node.id) || 0
  const ns = Number(node.namespace_id) || 0
  if (!id) return
  if (!(await confirmDelete(`prefix ${node.title}`))) return
  deleting.value = true
  try {
    await deletePrefix(ns, id)
    selectedPrefix.value = null
    hosts.value = null
    selectedCIDR.value = ''
    const query = search.value.trim()
    if (query) await runSearch(query)
    else await loadTree()
  } catch (err) {
    toast.add({
      color: 'error',
      title: 'Could not delete prefix',
      description: errMsg(err, 'Delete failed.'),
    })
  } finally {
    deleting.value = false
  }
}

watch(
  () => form.value.prefix,
  () => {
    if (createOpen.value) applyContext()
  },
)

onMounted(() => document.addEventListener('click', onDocClick))
onBeforeUnmount(() => document.removeEventListener('click', onDocClick))

watch(search, (value) => {
  if (value === ignoreSearch) {
    ignoreSearch = null
    return
  }
  window.clearTimeout(searchTimer)
  const query = value.trim()
  if (!query) {
    loadTree()
    return
  }
  searchTimer = window.setTimeout(() => runSearch(query), 200)
})

watch(createOpen, (isOpen) => {
  if (!isOpen) createAnchor.value = null
})

watch(open, (isOpen) => {
  if (!isOpen) {
    createOpen.value = false
    closeMenu()
    return
  }
  window.clearTimeout(searchTimer)
  search.value = ''
  loadTree()
})
</script>

<template>
  <UModal
    v-model:open="open"
    :dismissible="false"
    title="Pick IP address"
    :ui="{
      overlay: 'z-[55]',
      content: 'z-[55] sm:max-w-5xl w-[95vw]',
    }"
  >
    <template #body>
      <div class="flex flex-col gap-3 min-h-[28rem]">
        <SearchInput
          v-model="search"
          placeholder="Search prefixes, for example 172.25.250 or loopback"
        />
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3 min-h-0 flex-1">
          <div class="flex min-h-[22rem] flex-col gap-2">
            <div class="flex items-center justify-between gap-2">
              <div class="font-bold text-sm">Prefixes</div>
              <div v-if="authStore.canWrite" class="flex items-center gap-1">
                <UButton size="xs" icon="i-lucide-plus" label="New prefix" @click="openCreate" />
                <UButton
                  v-if="canDeletePrefix"
                  size="xs"
                  color="error"
                  variant="ghost"
                  icon="i-lucide-trash"
                  label="Delete"
                  :loading="deleting"
                  @click="removePrefix()"
                />
              </div>
            </div>
            <div class="flex h-[22rem] min-h-0 flex-col overflow-hidden">
              <div v-if="treeLoading" class="text-sm text-muted-color">Loading…</div>
              <div v-else-if="!sourceRows.length" class="text-sm text-muted-color">
                {{ treeEmpty }}
              </div>
              <IpamForestTree
                v-else
                ref="forest"
                tree-id="ipam-picker"
                @activate="onActivate"
                @contextmenu="onTreeMenu"
              />
            </div>
          </div>

          <div class="flex min-h-[22rem] flex-col gap-2 border border-default rounded-md p-2">
            <div class="flex items-center justify-between gap-2">
              <div class="font-bold text-sm truncate">
                {{
                  hosts?.page_prefix ||
                  (isAllocatedKind(selectedPrefix) ? selectedPrefix.title : '') ||
                  'Addresses'
                }}
              </div>
              <div v-if="hosts && hosts.page_count > 1" class="flex items-center gap-1 shrink-0">
                <UButton
                  size="xs"
                  color="neutral"
                  variant="outline"
                  icon="i-lucide-chevron-left"
                  :disabled="hosts.page <= 0"
                  @click="prevPage"
                />
                <span class="text-xs text-muted-color">
                  {{ hosts.page + 1 }}/{{ hosts.page_count }}
                </span>
                <UButton
                  size="xs"
                  color="neutral"
                  variant="outline"
                  icon="i-lucide-chevron-right"
                  :disabled="hosts.page + 1 >= hosts.page_count"
                  @click="nextPage"
                />
              </div>
            </div>
            <div class="min-h-0 flex-1 overflow-auto">
              <div v-if="!isAllocatedKind(selectedPrefix)" class="text-sm text-muted-color">
                Select a prefix, then a free address.
              </div>
              <div v-else-if="hostsLoading" class="text-sm text-muted-color">Loading…</div>
              <div
                v-else-if="hosts?.hosts?.length"
                class="grid gap-px"
                style="grid-template-columns: repeat(16, minmax(0, 1fr))"
              >
                <button
                  v-for="cell in hosts.hosts"
                  :key="cell.address"
                  type="button"
                  class="aspect-square text-[10px] leading-none rounded-sm flex items-center justify-center"
                  :class="hostClass(cell)"
                  :title="cell.cidr + (cell.allocated ? ' (allocated)' : ' (free)')"
                  :disabled="cell.allocated"
                  @click="pickHost(cell)"
                >
                  {{ lastOctet(cell.address) }}
                </button>
              </div>
              <div v-else class="text-sm text-muted-color">No addresses to show.</div>
            </div>
          </div>
        </div>
      </div>
    </template>
    <template #footer>
      <UButton label="Cancel" icon="i-lucide-x" variant="ghost" @click="open = false" />
    </template>
  </UModal>

  <FormModal
    v-model:open="createOpen"
    :source="form"
    :loading="saving"
    title="Add prefix"
    :ui="{ overlay: 'z-[58]', content: 'z-[58]' }"
  >
    <template #body>
      <p v-if="form.parent_title" class="mb-4 text-sm text-muted">
        {{ form.parent_kind === 'namespace' ? 'Under' : 'Inside' }} {{ form.parent_title }}.
      </p>
      <IpamPrefixForm
        v-model="form"
        autofocus-prefix
        show-vrf
        :vrf-name="form.vrf_name"
        :show-synced="!!form.netbox"
      />
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton label="Add" icon="i-lucide-check" :loading="saving" @click="savePrefix" />
      </div>
    </template>
  </FormModal>

  <Teleport v-if="menuHost" :to="menuHost">
    <div
      v-if="menuItems.length"
      class="ipam-context-menu"
      :style="{
        position: 'absolute',
        zIndex: 50,
        left: menu.x + 'px',
        top: menu.y + 'px',
      }"
      @click.stop
      @contextmenu.prevent
    >
      <button
        v-for="item in menuItems"
        :key="item.id"
        type="button"
        :class="{ danger: item.danger }"
        @click="runMenu(item.id)"
      >
        {{ item.label }}
      </button>
    </div>
  </Teleport>
</template>
