<script setup>
import { computed, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { getDevices } from '@/api/devices'
import {
  createGroup,
  createLocalAS,
  createRouter,
  createSession,
  createTable,
  deleteGroup,
  deleteLocalAS,
  deleteSession,
  deleteTable,
  listGroups,
  listIX,
  listIXAttachments,
  listIXLANs,
  listLocalAS,
  listPNIs,
  listPrefixLists,
  listRouters,
  listRouteMaps,
  listSessions,
  listTables,
  updateGroup,
  updateLocalAS,
  updateRouter,
  updateSession,
  updateTable,
} from '@/api/peering'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringSessionsTab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

const toast = useToast()
const authStore = useAuthStore()
const { ask, confirmDelete } = useConfirm()
const canWrite = computed(() => authStore.canWrite)

const devices = ref([])
const localAS = ref([])
const routers = ref([])
const tables = ref([])
const groups = ref([])
const sessions = ref([])
const pnis = ref([])
const attachments = ref([])
const lists = ref([])
const maps = ref([])
const loading = ref(true)
const error = ref(null)

const asDialog = ref(false)
const asForm = ref(emptyAS())
const asId = ref(null)
const tableDialog = ref(false)
const tableForm = ref(emptyTable())
const tableId = ref(null)
const groupDialog = ref(false)
const groupForm = ref(emptyGroup())
const groupId = ref(null)
const sessionDialog = ref(false)
const sessionForm = ref(emptySession())
const sessionId = ref(null)
const sessionPush = ref('')
const saving = ref(false)
const deleting = ref(false)

const kindItems = [
  { label: 'Internet exchange', value: 'ix' },
  { label: 'PNI', value: 'pni' },
]
const relationshipItems = [
  { label: 'Unset', value: 'none' },
  { label: 'Customer', value: 'customer' },
  { label: 'Peer', value: 'peer' },
  { label: 'Transit', value: 'transit' },
]
const triItems = [
  { label: 'Unset', value: 'none' },
  { label: 'On', value: 'true' },
  { label: 'Off', value: 'false' },
]
const actionItems = [
  { label: 'Warning', value: 'warning' },
  { label: 'Shutdown', value: 'shutdown' },
]

const deviceItems = computed(() =>
  devices.value.map((row) => ({ label: row.name || `Device ${row.id}`, value: String(row.id) })),
)
const asItems = computed(() =>
  localAS.value.map((row) => ({ label: `${row.asn} ${row.name}`, value: String(row.id) })),
)
const asItemsOptional = computed(() => [{ label: 'None', value: 'none' }, ...asItems.value])
const tableItems = computed(() =>
  tables.value.map((row) => ({
    label: `${deviceName(row.device_id)} ${row.vrf_name || 'global'}`,
    value: String(row.id),
  })),
)
const groupItems = computed(() => [
  { label: 'None', value: 'none' },
  ...groups.value
    .filter((row) => !sessionForm.value.table_id || String(row.table_id) === sessionForm.value.table_id)
    .map((row) => ({ label: row.name, value: String(row.id) })),
])
const pniItems = computed(() =>
  pnis.value.map((row) => ({
    label: `${row.name} ${[row.peer_ip4, row.peer_ip6].filter(Boolean).join(' ')}`,
    value: String(row.id),
  })),
)
const attachmentItems = computed(() =>
  attachments.value.map((row) => ({
    label: `${deviceName(row.device_id)} ${ifaceName(row.device_id, row.interface_id)} ${row.local_ip4 || row.local_ip6 || ''}`.trim(),
    value: String(row.id),
  })),
)
function policyItemsFor(family) {
  const items = [{ label: 'None', value: 'none' }]
  for (const row of lists.value) {
    if (!family || row.family === family) items.push({ label: `Prefix list ${row.name}`, value: `prefix_list:${row.id}` })
  }
  for (const row of maps.value) items.push({ label: `Route map ${row.name}`, value: `route_map:${row.id}` })
  return items
}
const policyItems = computed(() => policyItemsFor(''))
const policyItems4 = computed(() => policyItemsFor('ipv4'))
const policyItems6 = computed(() => policyItemsFor('ipv6'))

const { search: asSearch, filtered: filteredAS } = useSearch(localAS, (row) => valuesText(row.asn, row.name))
const { search: tableSearch, filtered: filteredTables } = useSearch(tables, (row) =>
  valuesText(deviceName(row.device_id), row.vrf_name || 'global'),
)
const { search: groupSearch, filtered: filteredGroups } = useSearch(groups, (row) =>
  valuesText(row.name, row.relationship, row.md5_set),
)
const { search: sessionSearch, filtered: filteredSessions } = useSearch(sessions, (row) =>
  valuesText(row.peer_ip4, row.peer_ip6, row.kind, row.remote_asn, row.description),
)

function deviceName(id) {
  return devices.value.find((row) => row.id === id)?.name || `Device ${id}`
}
function ifaceName(deviceId, ifaceId) {
  const device = devices.value.find((row) => row.id === deviceId)
  return device?.interfaces?.find((row) => row.id === ifaceId)?.name || `Interface ${ifaceId}`
}
function emptyAS() {
  return { asn: '', name: '', description: '' }
}
function emptyTable() {
  return { device_id: '', vrf_name: '', process_as: '' }
}
function emptyGroup() {
  return {
    table_id: '',
    name: '',
    remote_asn: '',
    local_as_id: 'none',
    gtsm_hops: '',
    bfd_enabled: 'none',
    graceful_restart: 'none',
    relationship: 'none',
    multihop: 'none',
    import_policy: 'none',
    export_policy: 'none',
    md5_secret: '',
    md5_clear: false,
  }
}
function peerLabel(row) {
  if (!row) return ''
  return [row.peer_ip4, row.peer_ip6].filter(Boolean).join(' ')
}
function emptySession() {
  return {
    table_id: '',
    group_id: 'none',
    kind: 'ix',
    ix_attachment_id: '',
    pni_id: '',
    peer_ip4: '',
    peer_ip6: '',
    local_as_id: 'none',
    remote_asn: '',
    relationship: 'none',
    import4_policy: 'none',
    export4_policy: 'none',
    import6_policy: 'none',
    export6_policy: 'none',
    gtsm_hops: '',
    bfd_enabled: 'none',
    graceful_restart: 'none',
    multihop: 'none',
    max_prefix: '',
    max_prefix_action: 'warning',
    enabled: true,
    description: '',
    md5_secret: '',
    md5_clear: false,
  }
}
function optNum(value) {
  if (value === '' || value == null) return null
  const n = Number(value)
  return Number.isInteger(n) ? n : value
}
function tri(value) {
  if (!value || value === 'none') return null
  return value === 'true'
}
function triValue(value) {
  if (value == null) return 'none'
  return value ? 'true' : 'false'
}
function policyValue(kind, id) {
  if (!kind || !id) return 'none'
  return `${kind}:${id}`
}
function policyPayload(value) {
  if (!value || value === 'none') return { kind: '', id: null }
  const [kind, id] = value.split(':')
  return { kind, id: Number(id) }
}
function fail(err, title) {
  toast.add({ color: 'error', title, description: err?.response?.data?.error })
}

function load() {
  loading.value = true
  error.value = null
  Promise.all([
    listLocalAS(),
    listRouters(),
    listTables(),
    listGroups(),
    listSessions(),
    listPNIs(),
    listPrefixLists(),
    listRouteMaps(),
    getDevices({ include: 'interfaces' }),
    listIX(),
  ])
    .then(async ([asRows, routerRows, tableRows, groupRows, sessionRows, pniRows, listRows, mapRows, deviceRows, ixRows]) => {
      localAS.value = asRows ?? []
      routers.value = routerRows ?? []
      tables.value = tableRows ?? []
      groups.value = groupRows ?? []
      sessions.value = sessionRows ?? []
      pnis.value = pniRows ?? []
      lists.value = listRows ?? []
      maps.value = mapRows ?? []
      devices.value = deviceRows ?? []
      const atts = []
      for (const ix of ixRows ?? []) {
        const lans = await listIXLANs(ix.id)
        for (const lan of lans ?? []) {
          const rows = await listIXAttachments(lan.id)
          for (const row of rows ?? []) atts.push(row)
        }
      }
      attachments.value = atts
    })
    .catch(() => {
      error.value = 'Failed to load sessions.'
    })
    .finally(() => {
      loading.value = false
    })
}

function openAS(row) {
  asId.value = row?.id ?? null
  asForm.value = row
    ? { asn: String(row.asn), name: row.name, description: row.description ?? '' }
    : emptyAS()
  asDialog.value = true
}
function saveAS() {
  saving.value = true
  const body = { asn: optNum(asForm.value.asn), name: asForm.value.name.trim(), description: asForm.value.description.trim() }
  const req = asId.value ? updateLocalAS(asId.value, body) : createLocalAS(body)
  req
    .then(() => {
      asDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function removeAS() {
  if (!asId.value || !(await confirmDelete(asForm.value.name))) return
  deleting.value = true
  deleteLocalAS(asId.value)
    .then(() => {
      asDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}

function openTable(row) {
  tableId.value = row?.id ?? null
  if (!row) {
    tableForm.value = emptyTable()
  } else {
    const router = routers.value.find((item) => item.device_id === row.device_id)
    tableForm.value = {
      device_id: String(row.device_id),
      vrf_name: row.vrf_name ?? '',
      process_as: router ? String(router.local_as_id) : '',
    }
  }
  tableDialog.value = true
}
function saveTable() {
  const deviceId = Number(tableForm.value.device_id)
  const processAs = Number(tableForm.value.process_as)
  if (!deviceId || !processAs) {
    toast.add({ color: 'error', title: 'Device and process ASN are required' })
    return
  }
  saving.value = true
  const existing = routers.value.find((row) => row.device_id === deviceId)
  const routerReq = existing
    ? updateRouter(existing.id, { device_id: deviceId, local_as_id: processAs, router_id: existing.router_id || '' })
    : createRouter({ device_id: deviceId, local_as_id: processAs, router_id: '' })
  const body = {
    device_id: deviceId,
    vrf_name: tableForm.value.vrf_name.trim(),
  }
  routerReq
    .then(() => (tableId.value ? updateTable(tableId.value, body) : createTable(body)))
    .then(() => {
      tableDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function removeTable() {
  if (!tableId.value || !(await confirmDelete(tableForm.value.vrf_name || 'global'))) return
  deleting.value = true
  deleteTable(tableId.value)
    .then(() => {
      tableDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}

function groupBody(form) {
  const imp = policyPayload(form.import_policy)
  const exp = policyPayload(form.export_policy)
  const body = {
    table_id: Number(form.table_id),
    name: form.name.trim(),
    remote_asn: optNum(form.remote_asn),
    gtsm_hops: optNum(form.gtsm_hops),
    bfd_enabled: tri(form.bfd_enabled),
    graceful_restart: tri(form.graceful_restart),
    relationship: form.relationship === 'none' ? '' : form.relationship,
    multihop: tri(form.multihop),
    local_as_id: form.local_as_id === 'none' ? null : Number(form.local_as_id),
    import_policy_kind: imp.kind,
    import_policy_id: imp.id,
    export_policy_kind: exp.kind,
    export_policy_id: exp.id,
  }
  if (form.md5_clear) body.md5_secret = ''
  else if (form.md5_secret) body.md5_secret = form.md5_secret
  return body
}
function openGroup(row) {
  groupId.value = row?.id ?? null
  groupForm.value = row
    ? {
        table_id: String(row.table_id),
        name: row.name,
        remote_asn: row.remote_asn ?? '',
        local_as_id: row.local_as_id ? String(row.local_as_id) : 'none',
        gtsm_hops: row.gtsm_hops ?? '',
        bfd_enabled: triValue(row.bfd_enabled),
        graceful_restart: triValue(row.graceful_restart),
        relationship: row.relationship || 'none',
        multihop: triValue(row.multihop),
        import_policy: policyValue(row.import_policy_kind, row.import_policy_id),
        export_policy: policyValue(row.export_policy_kind, row.export_policy_id),
        md5_secret: '',
        md5_clear: false,
      }
    : emptyGroup()
  groupDialog.value = true
}
function saveGroup() {
  saving.value = true
  const body = groupBody(groupForm.value)
  const req = groupId.value ? updateGroup(groupId.value, body) : createGroup(body)
  req
    .then(() => {
      groupDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function removeGroup() {
  if (!groupId.value || !(await confirmDelete(groupForm.value.name))) return
  deleting.value = true
  deleteGroup(groupId.value)
    .then(() => {
      groupDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}

function onPNI(id) {
  const row = pnis.value.find((item) => String(item.id) === id)
  if (!row) return
  sessionForm.value.peer_ip4 = row.peer_ip4 || ''
  sessionForm.value.peer_ip6 = row.peer_ip6 || ''
  if (row.remote_asn) sessionForm.value.remote_asn = String(row.remote_asn)
}
function sessionBody(form) {
  const imp4 = policyPayload(form.import4_policy)
  const exp4 = policyPayload(form.export4_policy)
  const imp6 = policyPayload(form.import6_policy)
  const exp6 = policyPayload(form.export6_policy)
  const body = {
    table_id: Number(form.table_id),
    group_id: form.group_id === 'none' ? null : Number(form.group_id),
    kind: form.kind,
    ix_attachment_id: form.kind === 'ix' ? Number(form.ix_attachment_id) : null,
    pni_id: form.kind === 'pni' ? Number(form.pni_id) : null,
    peer_ip4: form.peer_ip4.trim(),
    peer_ip6: form.peer_ip6.trim(),
    local_as_id: form.local_as_id === 'none' ? null : Number(form.local_as_id),
    remote_asn: optNum(form.remote_asn),
    relationship: form.relationship === 'none' ? '' : form.relationship,
    import4_policy_kind: imp4.kind,
    import4_policy_id: imp4.id,
    export4_policy_kind: exp4.kind,
    export4_policy_id: exp4.id,
    import6_policy_kind: imp6.kind,
    import6_policy_id: imp6.id,
    export6_policy_kind: exp6.kind,
    export6_policy_id: exp6.id,
    gtsm_hops: optNum(form.gtsm_hops),
    bfd_enabled: tri(form.bfd_enabled),
    graceful_restart: tri(form.graceful_restart),
    multihop: tri(form.multihop),
    max_prefix: optNum(form.max_prefix),
    max_prefix_action: form.max_prefix_action,
    enabled: !!form.enabled,
    description: form.description.trim(),
  }
  if (form.md5_clear) {
    body.md5_secret = ''
    body.md5_clear = true
  } else if (form.md5_secret) {
    body.md5_secret = form.md5_secret
    body.md5_clear = false
  }
  return body
}
function openSession(row) {
  sessionId.value = row?.id ?? null
  sessionPush.value = row?.push_state || ''
  sessionForm.value = row
    ? {
        table_id: String(row.table_id),
        group_id: row.group_id ? String(row.group_id) : 'none',
        kind: row.kind,
        ix_attachment_id: row.ix_attachment_id ? String(row.ix_attachment_id) : '',
        pni_id: row.pni_id ? String(row.pni_id) : '',
        peer_ip4: row.peer_ip4 || '',
        peer_ip6: row.peer_ip6 || '',
        local_as_id: row.local_as_id ? String(row.local_as_id) : 'none',
        remote_asn: row.remote_asn ?? '',
        relationship: row.relationship || 'none',
        import4_policy: policyValue(row.import4_policy_kind, row.import4_policy_id),
        export4_policy: policyValue(row.export4_policy_kind, row.export4_policy_id),
        import6_policy: policyValue(row.import6_policy_kind, row.import6_policy_id),
        export6_policy: policyValue(row.export6_policy_kind, row.export6_policy_id),
        gtsm_hops: row.gtsm_hops ?? '',
        bfd_enabled: triValue(row.bfd_enabled),
        graceful_restart: triValue(row.graceful_restart),
        multihop: triValue(row.multihop),
        max_prefix: row.max_prefix ?? '',
        max_prefix_action: row.max_prefix_action || 'warning',
        enabled: row.enabled,
        description: row.description ?? '',
        md5_secret: '',
        md5_clear: false,
      }
    : emptySession()
  sessionDialog.value = true
}
function saveSession() {
  saving.value = true
  const body = sessionBody(sessionForm.value)
  const req = sessionId.value ? updateSession(sessionId.value, body) : createSession(body)
  req
    .then(() => {
      sessionDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function removeSession() {
  if (!sessionId.value) return
  const pushed = sessionPush.value === 'pushed'
  if (pushed) {
    const yes = await ask({
      title: 'Remove from the router',
      message: `Delete session ${peerLabel(sessionForm.value)} and remove the neighbor from the router?`,
      detail: 'A prefix list other sessions still use stays on the router.',
    })
    if (!yes) return
  } else if (!(await confirmDelete(peerLabel(sessionForm.value)))) {
    return
  }
  deleting.value = true
  deleteSession(sessionId.value, pushed ? { push: 'true' } : undefined)
    .then(() => {
      sessionDialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}

useReloadWhenActive(() => props.active, load)
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-6 overflow-auto pb-4">
    <section class="card flex flex-col gap-3 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h4 class="m-0">Local AS</h4>
          <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openAS()" />
        </div>
        <SearchInput v-model="asSearch" />
      </div>
      <UTable
        :data="filteredAS"
        :columns="[
          { id: 'actions', header: '' },
          { accessorKey: 'asn', header: 'ASN' },
          { accessorKey: 'name', header: 'Name' },
        ]"
        :loading="loading"
        :empty="error || 'No local AS.'"
      >
        <template #actions-cell="{ row }">
          <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openAS(row.original)" />
        </template>
      </UTable>
    </section>

    <section class="card flex flex-col gap-3 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h4 class="m-0">Routing tables</h4>
          <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openTable()" />
        </div>
        <SearchInput v-model="tableSearch" />
      </div>
      <UTable
        :data="filteredTables"
        :columns="[
          { id: 'actions', header: '' },
          { id: 'device', header: 'Device' },
          { id: 'vrf', header: 'VRF' },
        ]"
        :loading="loading"
        empty="No routing tables."
      >
        <template #actions-cell="{ row }">
          <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openTable(row.original)" />
        </template>
        <template #device-cell="{ row }">{{ deviceName(row.original.device_id) }}</template>
        <template #vrf-cell="{ row }">{{ row.original.vrf_name || 'global' }}</template>
      </UTable>
    </section>

    <section class="card flex flex-col gap-3 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h4 class="m-0">Groups</h4>
          <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openGroup()" />
        </div>
        <SearchInput v-model="groupSearch" />
      </div>
      <UTable
        :data="filteredGroups"
        :columns="[
          { id: 'actions', header: '' },
          { accessorKey: 'name', header: 'Name' },
          { id: 'table', header: 'Table' },
          { accessorKey: 'relationship', header: 'Relationship' },
          { id: 'md5', header: 'MD5' },
        ]"
        :loading="loading"
        empty="No groups."
      >
        <template #actions-cell="{ row }">
          <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openGroup(row.original)" />
        </template>
        <template #table-cell="{ row }">
          {{ tableItems.find((item) => item.value === String(row.original.table_id))?.label || row.original.table_id }}
        </template>
        <template #md5-cell="{ row }">{{ row.original.md5_set ? 'Set' : '' }}</template>
      </UTable>
    </section>

    <section class="card flex flex-col gap-3 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h4 class="m-0">Sessions</h4>
          <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openSession()" />
        </div>
        <SearchInput v-model="sessionSearch" />
      </div>
      <UTable
        :data="filteredSessions"
        :columns="[
          { id: 'actions', header: '' },
          { id: 'peer', header: 'Peer' },
          { accessorKey: 'kind', header: 'Kind' },
          { accessorKey: 'remote_asn', header: 'Remote AS' },
          { id: 'enabled', header: 'Enabled' },
        ]"
        :loading="loading"
        empty="No sessions."
      >
        <template #actions-cell="{ row }">
          <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openSession(row.original)" />
        </template>
        <template #peer-cell="{ row }">{{ peerLabel(row.original) }}</template>
        <template #enabled-cell="{ row }">{{ row.original.enabled ? 'Yes' : 'No' }}</template>
      </UTable>
    </section>
  </div>

  <FormModal v-model:open="asDialog" :source="asForm" :title="asId ? 'Edit local AS' : 'New local AS'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="ASN" :ui="inlineField" required>
          <UInput v-model="asForm.asn" class="w-full font-mono" autofocus />
        </UFormField>
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="asForm.name" class="w-full" />
        </UFormField>
        <UFormField label="Description" :ui="inlineField">
          <UInput v-model="asForm.description" class="w-full" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="asId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="removeAS" />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="saveAS" />
      </div>
    </template>
  </FormModal>

  <FormModal v-model:open="tableDialog" :source="tableForm" :title="tableId ? 'Edit routing table' : 'New routing table'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Device" :ui="inlineField" required>
          <USelect v-model="tableForm.device_id" :items="deviceItems" class="w-full" />
        </UFormField>
        <UFormField label="VRF" :ui="inlineField" help="Empty is the global table. A named VRF is not entered by the shipped template.">
          <UInput v-model="tableForm.vrf_name" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Process ASN" :ui="inlineField" required help="The ASN in router bgp. Local-as toward a neighbor is set on the group or the session.">
          <USelect v-model="tableForm.process_as" :items="asItems" class="w-full" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="tableId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="removeTable" />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="saveTable" />
      </div>
    </template>
  </FormModal>

  <FormModal v-model:open="groupDialog" :source="groupForm" :title="groupId ? 'Edit group' : 'New group'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Table" :ui="inlineField" required>
          <USelect v-model="groupForm.table_id" :items="tableItems" class="w-full" />
        </UFormField>
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="groupForm.name" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Remote AS" :ui="inlineField">
          <UInput v-model="groupForm.remote_asn" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Local AS" :ui="inlineField" help="neighbor local-as on the peer group. Empty keeps the process ASN.">
          <USelect v-model="groupForm.local_as_id" :items="asItemsOptional" class="w-full" />
        </UFormField>
        <UFormField label="GTSM hops" :ui="inlineField" help="Empty leaves GTSM unset. 1..254.">
          <UInput v-model="groupForm.gtsm_hops" class="w-full" />
        </UFormField>
        <UFormField label="BFD" :ui="inlineField">
          <USelect v-model="groupForm.bfd_enabled" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Graceful restart" :ui="inlineField">
          <USelect v-model="groupForm.graceful_restart" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Relationship" :ui="inlineField">
          <USelect v-model="groupForm.relationship" :items="relationshipItems" class="w-full" />
        </UFormField>
        <UFormField label="Multihop" :ui="inlineField" help="Stored only. Effective on is refused when apply exists.">
          <USelect v-model="groupForm.multihop" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Import" :ui="inlineField" help="A prefix list applies only to its family. A route map applies to both.">
          <USelect v-model="groupForm.import_policy" :items="policyItems" class="w-full" />
        </UFormField>
        <UFormField label="Export" :ui="inlineField" help="A prefix list applies only to its family. A route map applies to both.">
          <USelect v-model="groupForm.export_policy" :items="policyItems" class="w-full" />
        </UFormField>
        <UFormField label="MD5" :ui="inlineField" help="Leave blank to keep the stored secret.">
          <UInput v-model="groupForm.md5_secret" type="password" class="w-full" autocomplete="new-password" />
        </UFormField>
        <UCheckbox v-if="groupId" v-model="groupForm.md5_clear" label="Clear MD5" />
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="groupId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="removeGroup" />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="saveGroup" />
      </div>
    </template>
  </FormModal>

  <FormModal v-model:open="sessionDialog" :source="sessionForm" :title="sessionId ? 'Edit session' : 'New session'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Table" :ui="inlineField" required>
          <USelect v-model="sessionForm.table_id" :items="tableItems" class="w-full" />
        </UFormField>
        <UFormField label="Group" :ui="inlineField">
          <USelect v-model="sessionForm.group_id" :items="groupItems" class="w-full" />
        </UFormField>
        <UFormField label="Kind" :ui="inlineField" required>
          <USelect v-model="sessionForm.kind" :items="kindItems" class="w-full" />
        </UFormField>
        <UFormField v-if="sessionForm.kind === 'ix'" label="Attachment" :ui="inlineField" required>
          <USelect v-model="sessionForm.ix_attachment_id" :items="attachmentItems" class="w-full" />
        </UFormField>
        <UFormField v-else label="PNI" :ui="inlineField" required>
          <USelect v-model="sessionForm.pni_id" :items="pniItems" class="w-full" @update:model-value="onPNI" />
        </UFormField>
        <UFormField label="Peer IPv4" :ui="inlineField" help="Leave blank for an IPv6-only neighbor. At least one address is required.">
          <UInput v-model="sessionForm.peer_ip4" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Peer IPv6" :ui="inlineField">
          <UInput v-model="sessionForm.peer_ip6" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Remote AS" :ui="inlineField">
          <UInput v-model="sessionForm.remote_asn" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Local AS" :ui="inlineField" help="neighbor local-as for this session. Empty uses the group, then the process ASN.">
          <USelect v-model="sessionForm.local_as_id" :items="asItemsOptional" class="w-full" />
        </UFormField>
        <UFormField label="Relationship" :ui="inlineField">
          <USelect v-model="sessionForm.relationship" :items="relationshipItems" class="w-full" />
        </UFormField>
        <UFormField label="Import IPv4" :ui="inlineField">
          <USelect v-model="sessionForm.import4_policy" :items="policyItems4" class="w-full" />
        </UFormField>
        <UFormField label="Export IPv4" :ui="inlineField">
          <USelect v-model="sessionForm.export4_policy" :items="policyItems4" class="w-full" />
        </UFormField>
        <UFormField label="Import IPv6" :ui="inlineField">
          <USelect v-model="sessionForm.import6_policy" :items="policyItems6" class="w-full" />
        </UFormField>
        <UFormField label="Export IPv6" :ui="inlineField">
          <USelect v-model="sessionForm.export6_policy" :items="policyItems6" class="w-full" />
        </UFormField>
        <UFormField label="GTSM hops" :ui="inlineField">
          <UInput v-model="sessionForm.gtsm_hops" class="w-full" />
        </UFormField>
        <UFormField label="BFD" :ui="inlineField">
          <USelect v-model="sessionForm.bfd_enabled" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Graceful restart" :ui="inlineField">
          <USelect v-model="sessionForm.graceful_restart" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Multihop" :ui="inlineField">
          <USelect v-model="sessionForm.multihop" :items="triItems" class="w-full" />
        </UFormField>
        <UFormField label="Max prefix" :ui="inlineField">
          <UInput v-model="sessionForm.max_prefix" class="w-full" />
        </UFormField>
        <UFormField label="Max-prefix action" :ui="inlineField">
          <USelect v-model="sessionForm.max_prefix_action" :items="actionItems" class="w-full" />
        </UFormField>
        <UFormField label="Description" :ui="inlineField">
          <UInput v-model="sessionForm.description" class="w-full" />
        </UFormField>
        <UCheckbox v-model="sessionForm.enabled" label="Enabled" />
        <UFormField label="MD5" :ui="inlineField" help="Leave blank to keep the stored secret.">
          <UInput v-model="sessionForm.md5_secret" type="password" class="w-full" autocomplete="new-password" />
        </UFormField>
        <UCheckbox v-if="sessionId" v-model="sessionForm.md5_clear" label="Clear MD5" />
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="sessionId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="removeSession" />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="saveSession" />
      </div>
    </template>
  </FormModal>
</template>
