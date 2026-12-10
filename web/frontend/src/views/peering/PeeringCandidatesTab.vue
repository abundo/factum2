<script setup>
import { computed, ref, watch } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { getDevices } from '@/api/devices'
import {
  acceptCandidate,
  dismissCandidate,
  listCandidates,
  listTables,
  refreshPeeringDB,
} from '@/api/peering'
import FormModal from '@/components/FormModal.vue'
import InfoPopover from '@/components/InfoPopover.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringCandidatesTab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

const toast = useToast()
const authStore = useAuthStore()
const items = ref([])
const devices = ref([])
const tables = ref([])
const loading = ref(true)
const refreshing = ref(false)
const error = ref(null)
const acting = ref(null)
const dialog = ref(false)
const saving = ref(false)
const selected = ref(null)
const form = ref(emptyForm())
const canWrite = computed(() => authStore.canWrite)

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'asn', header: 'ASN' },
  { id: 'addresses', header: 'Addresses' },
  { accessorKey: 'speed', header: 'Speed' },
  { id: 'operational', header: 'Operational' },
  { accessorKey: 'state', header: 'State' },
  { id: 'suggestion', header: 'PeeringDB suggestion, not a filter.' },
]

const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.asn, row.ipaddr4, row.ipaddr6, row.state, row.speed),
)

const deviceItems = computed(() =>
  devices.value.map((row) => ({ label: row.name || `Device ${row.id}`, value: String(row.id) })),
)
const ifaceItems = computed(() => {
  const device = devices.value.find((row) => String(row.id) === form.value.device_id)
  return (device?.interfaces ?? []).map((row) => ({ label: row.name, value: String(row.id) }))
})
const tableItems = computed(() =>
  tables.value
    .filter((row) => String(row.device_id) === form.value.device_id)
    .map((row) => ({
      label: row.vrf_name ? row.vrf_name : 'global',
      value: String(row.id),
    })),
)

function emptyForm() {
  return { device_id: '', interface_id: '', table_id: '' }
}

function addresses(row) {
  return [row.ipaddr4, row.ipaddr6].filter(Boolean).join(' ')
}

function suggestion(row) {
  return `IPv4 ${row.suggested_max_prefix4 || 0}, IPv6 ${row.suggested_max_prefix6 || 0}`
}

function fail(err, title) {
  toast.add({ color: 'error', title, description: err?.response?.data?.error })
}

function load() {
  loading.value = true
  error.value = null
  Promise.all([listCandidates(), listTables(), getDevices({ include: 'interfaces' })])
    .then(([rows, tableRows, deviceRows]) => {
      items.value = rows ?? []
      tables.value = tableRows ?? []
      devices.value = deviceRows ?? []
    })
    .catch(() => {
      error.value = 'Failed to load candidates.'
    })
    .finally(() => {
      loading.value = false
    })
}

function refresh() {
  refreshing.value = true
  refreshPeeringDB()
    .then((data) => {
      toast.add({
        color: 'success',
        title: 'PeeringDB refreshed',
        description: `${data?.candidates ?? 0} candidates written`,
      })
      load()
    })
    .catch((err) => fail(err, 'Refresh failed'))
    .finally(() => {
      refreshing.value = false
    })
}

function openAccept(row) {
  selected.value = row
  form.value = emptyForm()
  dialog.value = true
}

function accept() {
  const deviceID = Number(form.value.device_id)
  const interfaceID = Number(form.value.interface_id)
  const tableID = Number(form.value.table_id)
  if (!deviceID || !interfaceID || !tableID) {
    toast.add({ color: 'error', title: 'Device, interface, and table are required' })
    return
  }
  saving.value = true
  acceptCandidate(selected.value.id, {
    device_id: deviceID,
    interface_id: interfaceID,
    table_id: tableID,
  })
    .then((data) => {
      dialog.value = false
      toast.add({
        color: 'success',
        title: 'Disabled session created',
        description: `${data?.sessions?.length ?? 0} session(s). Nothing was pushed.`,
      })
      load()
    })
    .catch((err) => fail(err, 'Accept failed'))
    .finally(() => {
      saving.value = false
    })
}

function dismiss(row) {
  acting.value = row.id
  dismissCandidate(row.id)
    .then(() => load())
    .catch((err) => fail(err, 'Dismiss failed'))
    .finally(() => {
      acting.value = null
    })
}

watch(
  () => form.value.device_id,
  () => {
    form.value.interface_id = ''
    form.value.table_id = ''
  },
)

useReloadWhenActive(() => props.active, load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="mb-4 flex shrink-0 flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h4 class="m-0">PeeringDB candidates</h4>
        <InfoPopover label="About PeeringDB candidates">
          <ul>
            <li>Refresh writes suggestions.</li>
            <li>Accept creates a disabled session on an existing exchange attachment.</li>
            <li>Prefixes are not copied.</li>
            <li>The max-prefix numbers are a PeeringDB suggestion, not a filter.</li>
          </ul>
        </InfoPopover>
        <UButton
          v-if="canWrite"
          label="Refresh"
          icon="i-lucide-refresh-cw"
          color="neutral"
          size="sm"
          :loading="refreshing"
          @click="refresh"
        />
      </div>
      <SearchInput v-model="search" />
    </div>
    <UTable
      :data="filtered"
      :columns="columns"
      :loading="loading"
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No candidates.')"
      sticky
      class="min-h-0 flex-1"
    >
      <template #actions-cell="{ row }">
        <div v-if="canWrite && row.original.state === 'proposed'" class="flex gap-1">
          <UButton label="Accept" size="sm" variant="outline" @click="openAccept(row.original)" />
          <UButton
            label="Dismiss"
            size="sm"
            variant="ghost"
            :loading="acting === row.original.id"
            @click="dismiss(row.original)"
          />
        </div>
      </template>
      <template #addresses-cell="{ row }">{{ addresses(row.original) }}</template>
      <template #operational-cell="{ row }">{{ row.original.operational ? 'Yes' : 'No' }}</template>
      <template #suggestion-cell="{ row }">{{ suggestion(row.original) }}</template>
    </UTable>
  </div>

  <FormModal v-model:open="dialog" :source="form" title="Accept candidate">
    <template #body>
      <div class="flex flex-col gap-4">
        <div class="flex items-center gap-1 text-sm">
          <span v-if="selected">PeeringDB suggestion: {{ suggestion(selected) }}</span>
          <InfoPopover label="About accepting a candidate">
            <ul>
              <li>Creates a disabled session for each address on this candidate.</li>
              <li>The local address comes from an attachment that already exists.</li>
              <li>The PeeringDB figure is a suggestion. It is not a filter.</li>
            </ul>
          </InfoPopover>
        </div>
        <UFormField label="Device" :ui="inlineField" required>
          <USelect v-model="form.device_id" :items="deviceItems" class="w-full" />
        </UFormField>
        <UFormField label="Interface" :ui="inlineField" required>
          <USelect v-model="form.interface_id" :items="ifaceItems" class="w-full" />
        </UFormField>
        <UFormField label="Table" :ui="inlineField" required>
          <USelect v-model="form.table_id" :items="tableItems" class="w-full" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton
          v-if="canWrite"
          label="Accept"
          icon="i-lucide-check"
          :loading="saving"
          @click="accept"
        />
      </div>
    </template>
  </FormModal>
</template>
