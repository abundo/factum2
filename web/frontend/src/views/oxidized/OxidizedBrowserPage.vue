<script setup>
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getOxidizedNodes } from '@/api/oxidized'
import OxidizedNodeDialog from '@/components/OxidizedNodeDialog.vue'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { apiError, formatOxidizedTime, nodeKey, nodeMatches, statusColor } from '@/utils/oxidized'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'OxidizedBrowserPage' })

const route = useRoute()
const router = useRouter()

const nodes = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'name', desc: false }])
const { search, filtered } = useSearch(nodes, (row) =>
  valuesText(
    row.name,
    row.ip,
    row.model,
    row.group,
    row.status,
    formatOxidizedTime(row.time),
    formatOxidizedTime(row.mtime),
  ),
)

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'ip', header: 'IP' },
  { accessorKey: 'model', header: 'Model' },
  { accessorKey: 'group', header: 'Group' },
  { accessorKey: 'status', header: 'Status' },
  { accessorKey: 'time', header: 'Last backup' },
  { accessorKey: 'mtime', header: 'Last change' },
]

const detailOpen = ref(false)
const selected = ref(null)

function load() {
  loading.value = true
  error.value = null
  getOxidizedNodes()
    .then((data) => {
      nodes.value = data ?? []
    })
    .catch((err) => {
      error.value = apiError(err, 'Failed to load Oxidized nodes.')
      nodes.value = []
    })
    .finally(() => {
      loading.value = false
    })
}

function openNode(node) {
  selected.value = node
  detailOpen.value = true
  const key = nodeKey(node)
  if (route.query.node !== key) {
    router.replace({ query: { ...route.query, node: key } })
  }
}

watch(detailOpen, (open) => {
  if (!open && route.query.node) {
    const q = { ...route.query }
    delete q.node
    router.replace({ query: q })
  }
})

onMounted(() => {
  load()
})

watch(
  () => [loading.value, nodes.value, route.query.node],
  () => {
    const want = route.query.node
    if (loading.value || !want || detailOpen.value) {
      return
    }
    const match = nodes.value.find((n) => nodeMatches(n, want))
    if (match) {
      openNode(match)
    }
  },
)
</script>

<template>
  <div class="card">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4">
      <div class="flex items-center gap-1">
        <h4 class="m-0">Oxidized</h4>
        <InfoPopover label="About Oxidized">
          <ul>
            <li>Configurations stored by Oxidized, with history and diffs.</li>
            <li>The API lists only devices currently in router.db.</li>
            <li>Removed devices stay in git unless clean_obsolete_nodes is on.</li>
            <li>Those older nodes cannot be opened here.</li>
          </ul>
        </InfoPopover>
      </div>
      <div class="flex gap-2 items-center">
        <UButton
          icon="i-lucide-refresh-cw"
          variant="outline"
          color="neutral"
          size="sm"
          :loading="loading"
          @click="load"
        />
        <SearchInput v-model="search" />
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" :title="error" class="mb-4" />

    <UTable
      v-model:sorting="sorting"
      :data="filtered"
      :columns="columns"
      :loading="loading"
      :empty="
        error ||
        (search && nodes.length ? 'Nothing matches the search.' : 'No devices in Oxidized.')
      "
      :virtualize="{ estimateSize: 46 }"
      class="max-h-[calc(100vh-320px)]"
    >
      <template
        v-for="col in columns.filter((c) => c.id !== 'actions')"
        :key="col.accessorKey"
        #[`${col.accessorKey}-header`]="{ column }"
      >
        <SortableColumnHeader :column="column" :label="col.header" />
      </template>

      <template #actions-cell="{ row }">
        <UButton
          label="Browse"
          icon="i-lucide-file-search"
          size="sm"
          variant="outline"
          color="neutral"
          @click="openNode(row.original)"
        />
      </template>
      <template #status-cell="{ row }">
        <UBadge
          v-if="row.original.status"
          :label="row.original.status"
          :color="statusColor(row.original.status)"
          variant="subtle"
        />
      </template>
      <template #time-cell="{ row }">
        {{ formatOxidizedTime(row.original.time) }}
      </template>
      <template #mtime-cell="{ row }">
        {{ formatOxidizedTime(row.original.mtime) }}
      </template>
    </UTable>
  </div>

  <OxidizedNodeDialog v-model:open="detailOpen" :node="selected" />
</template>
