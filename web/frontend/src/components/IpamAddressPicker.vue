<script setup>
import { computed, ref, watch } from 'vue'
import { getForest, getPrefixHosts, listVrfs, searchForest } from '@/api/ipam'
import IpamPickerTree from '@/components/IpamPickerTree.vue'
import SearchInput from '@/components/SearchInput.vue'

defineOptions({ name: 'IpamAddressPicker' })

const props = defineProps({
  // Interface VRF name. When passed (including ''), only matching IPAM
  // VRFs are listed: empty means the default VRF, otherwise exact name.
  // Omitted on the IPAM address page so the full VRF list is shown.
  vrf: { type: String, default: undefined },
})

const open = defineModel('open', { type: Boolean })
const emit = defineEmits(['select'])

const search = ref('')
const searching = ref(false)
const treeLoading = ref(false)
const prefixes = ref([])
const expanded = ref({})
const selectedPrefix = ref(null)

const hosts = ref(null)
const hostsLoading = ref(false)
const hostPage = ref(0)
const selectedCIDR = ref('')

let searchTimer = 0

function vrfConstraintActive() {
  return props.vrf !== undefined && props.vrf !== null
}

function vrfMatchesInterface(v) {
  if (!vrfConstraintActive()) return true
  const name = props.vrf.trim()
  if (!name) return !!v.is_default
  return v.name === name
}

function vrfLabel(v) {
  if (!v) return ''
  const ns = v.namespace_name ? `${v.namespace_name} / ` : ''
  return `${ns}${v.name}`
}

const treeEmpty = computed(() => {
  if (search.value.trim()) return 'Nothing matches the search.'
  return vrfConstraintActive() ? 'No prefixes in this VRF.' : 'No prefixes.'
})

function toNode(n) {
  return {
    key: n.key,
    title: n.title,
    lazy: !!n.lazy,
    children: Array.isArray(n.children) ? n.children.map(toNode) : [],
    loaded: Array.isArray(n.children) && n.children.length > 0,
    ...n.data,
  }
}

function expandAll(nodes, acc = {}) {
  for (const n of nodes) {
    if (n.children?.length) {
      acc[n.key] = true
      expandAll(n.children, acc)
    }
  }
  return acc
}

async function loadTree() {
  treeLoading.value = true
  selectedPrefix.value = null
  hosts.value = null
  selectedCIDR.value = ''
  expanded.value = {}
  try {
    if (vrfConstraintActive()) {
      const rows = (await listVrfs()) ?? []
      const matches = rows.filter(vrfMatchesInterface)
      if (matches.length === 1) {
        const kids = await getForest(`vrf:${matches[0].id}`)
        prefixes.value = (kids ?? []).map(toNode)
      } else {
        prefixes.value = matches.map((v) => ({
          key: `vrf:${v.id}`,
          title: vrfLabel(v),
          description: v.description || '',
          lazy: true,
          children: [],
          kind: 'vrf',
          type: 'vrf',
        }))
      }
    } else {
      const rows = await getForest()
      prefixes.value = (rows ?? []).map(toNode)
    }
  } catch {
    prefixes.value = []
  } finally {
    treeLoading.value = false
  }
}

async function runSearch(query) {
  searching.value = true
  treeLoading.value = true
  selectedPrefix.value = null
  hosts.value = null
  selectedCIDR.value = ''
  try {
    const vrf = vrfConstraintActive() ? props.vrf : undefined
    const rows = await searchForest(query, vrf)
    prefixes.value = (rows ?? []).map(toNode)
    expanded.value = expandAll(prefixes.value)
  } catch {
    prefixes.value = []
    expanded.value = {}
  } finally {
    treeLoading.value = false
  }
}

function isAllocatedKind(node) {
  return (node.kind || node.type) === 'allocated'
}

async function toggleExpand(node) {
  if (!node.lazy && !(node.children && node.children.length)) return
  const next = !expanded.value[node.key]
  expanded.value = { ...expanded.value, [node.key]: next }
  if (!next || searching.value || node.loaded || (node.children && node.children.length)) return
  const rows = await getForest(node.key)
  node.children = (rows ?? []).map(toNode)
  node.loaded = true
}

function clickPrefix(node) {
  if (!isAllocatedKind(node)) {
    toggleExpand(node)
    return
  }
  selectedPrefix.value = node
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

watch(search, (value) => {
  window.clearTimeout(searchTimer)
  const query = value.trim()
  if (!query) {
    searching.value = false
    loadTree()
    return
  }
  searchTimer = window.setTimeout(() => runSearch(query), 200)
})

watch(open, (isOpen) => {
  if (!isOpen) return
  window.clearTimeout(searchTimer)
  search.value = ''
  searching.value = false
  loadTree()
})
</script>

<template>
  <UModal
    v-model:open="open"
    :dismissible="false"
    title="Pick IP address"
    :ui="{ content: 'sm:max-w-5xl w-[95vw]' }"
  >
    <template #body>
      <div class="flex flex-col gap-3 min-h-[28rem]">
        <SearchInput
          v-model="search"
          placeholder="Search prefixes, for example 172.25.250 or loopback"
        />
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3 min-h-0 flex-1">
          <div class="flex min-h-[22rem] flex-col gap-2 border border-default rounded-md p-2">
            <div class="font-bold text-sm">Prefixes</div>
            <div class="min-h-0 flex-1 overflow-auto font-mono text-sm">
              <div v-if="treeLoading" class="text-muted-color font-sans">Loading…</div>
              <div v-else-if="!prefixes.length" class="text-muted-color font-sans">
                {{ treeEmpty }}
              </div>
              <IpamPickerTree
                v-else
                :nodes="prefixes"
                :expanded="expanded"
                :selected-key="selectedPrefix?.key"
                @toggle="toggleExpand"
                @select="clickPrefix"
              />
            </div>
          </div>

          <div class="flex min-h-[22rem] flex-col gap-2 border border-default rounded-md p-2">
            <div class="flex items-center justify-between gap-2">
              <div class="font-bold text-sm truncate">
                {{ hosts?.page_prefix || selectedPrefix?.title || 'Addresses' }}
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
              <div v-if="!selectedPrefix" class="text-sm text-muted-color">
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
</template>
