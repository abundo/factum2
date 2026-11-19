<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getDevice, getDeviceImpact, getDevices } from '@/api/devices'
import DeviceCreateWizard from '@/components/DeviceCreateWizard.vue'
import DeviceDetailDialog from '@/components/DeviceDetailDialog.vue'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

const route = useRoute()
const authStore = useAuthStore()

const devices = ref([])
const loading = ref(true)
const error = ref(null)

const sorting = ref([{ id: 'name', desc: false }])
const {
  search: deviceSearch,
  words: deviceWords,
  filtered: filteredDevices,
} = useSearch(devices, (d) =>
  valuesText(
    d.name,
    d.site,
    d.role,
    d.virtual_chassis?.name,
    d.status,
    d.manufacturer,
    d.model_name,
    d.primary_ipv4,
    d.impact?.service_count,
    d.impact?.customer_count,
  ),
)
const deviceEmpty = computed(() => {
  if (error.value) return error.value
  if (deviceWords.value.length && devices.value.length) return 'Nothing matches the search.'
  return 'No devices found.'
})

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'site', header: 'Site' },
  { accessorKey: 'role', header: 'Role' },
  { id: 'chassis', header: 'Chassis' },
  { accessorKey: 'status', header: 'Status' },
  { id: 'affected', header: 'Affected' },
  { accessorKey: 'manufacturer', header: 'Manufacturer' },
  { accessorKey: 'model_name', header: 'Model' },
  { accessorKey: 'primary_ipv4', header: 'IPv4' },
]

const createDialog = ref(false)

const detailOpen = ref(false)
const detailId = ref(0)

function openNew() {
  createDialog.value = true
}

function onDeviceCreated(device) {
  loadDevices()
  if (device?.id) showDetail(device)
}

function loadDevices() {
  loading.value = true
  error.value = null
  getDevices()
    .then((data) => {
      devices.value = data ?? []
      const down = devices.value.filter((d) =>
        ['offline', 'failed', 'decommissioning'].includes((d.status ?? '').toLowerCase()),
      )
      Promise.all(
        down.map((d) =>
          getDeviceImpact(d.id)
            .then((imp) => {
              d.impact = imp
            })
            .catch(() => {}),
        ),
      ).then(() => {
        devices.value = [...devices.value]
      })
    })
    .catch(() => {
      error.value = 'Failed to load devices.'
    })
    .finally(() => {
      loading.value = false
      openFromQuery()
    })
}

function chassisMemberRole(member) {
  if (!member) return ''
  if (member.master) return 'shelf controller'
  return member.position ? `degree ${member.position}` : 'degree'
}

function statusColor(status) {
  switch ((status ?? '').toLowerCase()) {
    case 'active':
      return 'success'
    case 'offline':
    case 'failed':
    case 'decommissioning':
      return 'error'
    case 'staged':
    case 'planned':
      return 'warning'
    default:
      return 'neutral'
  }
}

function showDetail(row) {
  const id = Number(row?.id) || 0
  if (!id) return
  detailId.value = id
  detailOpen.value = true
}

function openFromQuery() {
  const id = Number(route.query.id)
  if (!id) return
  const row = devices.value.find((d) => d.id === id)
  if (row) showDetail(row)
  else
    getDevice(id)
      .then((d) => showDetail(d))
      .catch(() => {})
}

watch(
  () => route.query.id,
  () => openFromQuery(),
)

onMounted(() => {
  loadDevices()
})
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex items-center gap-2">
        <h4 class="m-0">Devices</h4>
        <UButton
          v-if="authStore.canWrite"
          label="New"
          icon="i-lucide-plus"
          color="neutral"
          size="sm"
          @click="openNew"
        />
      </div>
      <SearchInput v-model="deviceSearch" />
    </div>

    <UTable
      v-model:sorting="sorting"
      :data="filteredDevices"
      :columns="columns"
      :loading="loading"
      :empty="deviceEmpty"
      :virtualize="{ estimateSize: 46 }"
      sticky
      class="min-h-0 flex-1"
    >
      <template
        v-for="col in columns.filter((c) => c.id !== 'actions')"
        :key="col.id || col.accessorKey"
        #[`${col.accessorKey}-header`]="{ column }"
      >
        <SortableColumnHeader :column="column" :label="col.header" />
      </template>

      <template #actions-cell="{ row }">
        <UButton
          icon="i-lucide-pencil"
          variant="outline"
          size="sm"
          @click="showDetail(row.original)"
        />
      </template>
      <template #chassis-cell="{ row }">
        <span v-if="row.original.virtual_chassis">
          {{ row.original.virtual_chassis.name }}
          <span class="text-muted-color">
            ·
            {{
              chassisMemberRole({
                master: row.original.virtual_chassis.master,
                position: row.original.vc_position,
              })
            }}
          </span>
        </span>
        <span v-else class="text-muted-color">—</span>
      </template>
      <template #status-cell="{ row }">
        <UBadge
          v-if="row.original.status"
          :label="row.original.status"
          :color="statusColor(row.original.status)"
          variant="subtle"
        />
      </template>
      <template #affected-cell="{ row }">
        <span v-if="row.original.impact">
          {{ row.original.impact.service_count }} / {{ row.original.impact.customer_count }}
        </span>
        <span v-else class="text-muted-color">—</span>
      </template>
    </UTable>
  </div>

  <DeviceDetailDialog v-model:open="detailOpen" :device-id="detailId" @changed="loadDevices" />

  <DeviceCreateWizard v-model:open="createDialog" @created="onDeviceCreated" />
</template>
