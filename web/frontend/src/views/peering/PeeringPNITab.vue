<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { getDevices } from '@/api/devices'
import {
  createPNI,
  createSpoofACL,
  deletePNI,
  deleteSpoofACL,
  listPNIs,
  listPrefixLists,
  listSpoofACLs,
  updatePNI,
  updateSpoofACL,
} from '@/api/peering'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringPNITab' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const canWrite = computed(() => authStore.canWrite)

const items = ref([])
const devices = ref([])
const lists = ref([])
const acls = ref([])
const loading = ref(true)
const error = ref(null)
const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const familyItems = [
  { label: 'IPv4', value: 'ipv4' },
  { label: 'IPv6', value: 'ipv6' },
]
const { search, filtered } = useSearch(items, (row) => valuesText(row.name, row.peer_ip, row.family, row.remote_asn))
const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { id: 'device', header: 'Device' },
  { accessorKey: 'peer_ip', header: 'Peer' },
  { accessorKey: 'family', header: 'Family' },
]
const deviceItems = computed(() =>
  devices.value.map((row) => ({ label: row.name || `Device ${row.id}`, value: String(row.id) })),
)
const ifaceItems = computed(() => {
  const device = devices.value.find((row) => String(row.id) === form.value.device_id)
  return (device?.interfaces ?? []).map((row) => ({ label: row.name, value: String(row.id) }))
})
const listItems = computed(() =>
  lists.value
    .filter((row) => row.family === form.value.family)
    .map((row) => ({ label: row.name, value: String(row.id) })),
)
const acl = computed(() => acls.value.find((row) => row.pni_id === editingId.value) || null)

function emptyForm() {
  return {
    name: '',
    device_id: '',
    interface_id: '',
    family: 'ipv4',
    local_ip: '',
    peer_ip: '',
    remote_asn: '',
    enabled: true,
    acl_name: '',
    acl_list: '',
  }
}
function deviceName(id) {
  return devices.value.find((row) => row.id === id)?.name || id
}
function fail(err, title) {
  toast.add({ color: 'error', title, description: err?.response?.data?.error })
}
function load() {
  loading.value = true
  error.value = null
  Promise.all([listPNIs(), listSpoofACLs(), listPrefixLists(), getDevices({ include: 'interfaces' })])
    .then(([rows, aclRows, listRows, deviceRows]) => {
      items.value = rows ?? []
      acls.value = aclRows ?? []
      lists.value = listRows ?? []
      devices.value = deviceRows ?? []
    })
    .catch(() => {
      error.value = 'Failed to load PNIs.'
    })
    .finally(() => {
      loading.value = false
    })
}
function openNew() {
  editingId.value = null
  form.value = emptyForm()
  dialog.value = true
}
function openEdit(row) {
  editingId.value = row.id
  const existing = acls.value.find((item) => item.pni_id === row.id)
  form.value = {
    name: row.name,
    device_id: String(row.device_id),
    interface_id: String(row.interface_id),
    family: row.family,
    local_ip: row.local_ip,
    peer_ip: row.peer_ip,
    remote_asn: row.remote_asn ?? '',
    enabled: row.enabled,
    acl_name: existing?.name ?? '',
    acl_list: existing ? String(existing.prefix_list_id) : '',
  }
  dialog.value = true
}
function save() {
  const remote = form.value.remote_asn === '' ? null : Number(form.value.remote_asn)
  const body = {
    name: form.value.name.trim(),
    device_id: Number(form.value.device_id),
    interface_id: Number(form.value.interface_id),
    family: form.value.family,
    local_ip: form.value.local_ip.trim(),
    peer_ip: form.value.peer_ip.trim(),
    remote_asn: Number.isInteger(remote) ? remote : null,
    enabled: !!form.value.enabled,
  }
  saving.value = true
  const req = editingId.value ? updatePNI(editingId.value, body) : createPNI(body)
  req
    .then((row) => {
      editingId.value = row.id
      dialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function remove() {
  if (!editingId.value || !(await confirmDelete(form.value.name))) return
  deleting.value = true
  deletePNI(editingId.value)
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}
function saveACL() {
  if (!editingId.value) return
  const body = {
    name: form.value.acl_name.trim(),
    kind: 'edge',
    pni_id: editingId.value,
    family: form.value.family,
    prefix_list_id: Number(form.value.acl_list),
  }
  const req = acl.value ? updateSpoofACL(acl.value.id, body) : createSpoofACL(body)
  req
    .then(() => {
      toast.add({ color: 'success', title: 'Edge ACL saved', duration: 2000 })
      return listSpoofACLs()
    })
    .then((rows) => {
      acls.value = rows ?? []
    })
    .catch((err) => fail(err, 'ACL save failed'))
}
function removeACL() {
  if (!acl.value) return
  deleteSpoofACL(acl.value.id)
    .then(() => listSpoofACLs())
    .then((rows) => {
      acls.value = rows ?? []
      form.value.acl_name = ''
      form.value.acl_list = ''
    })
    .catch((err) => fail(err, 'Delete failed'))
}

onMounted(load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="mb-4 flex shrink-0 flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h4 class="m-0">PNIs</h4>
        <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openNew" />
      </div>
      <SearchInput v-model="search" />
    </div>
    <UTable
      :data="filtered"
      :columns="columns"
      :loading="loading"
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No PNIs.')"
      sticky
      class="min-h-0 flex-1"
    >
      <template #actions-cell="{ row }">
        <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openEdit(row.original)" />
      </template>
      <template #device-cell="{ row }">{{ deviceName(row.original.device_id) }}</template>
    </UTable>
  </div>

  <FormModal v-model:open="dialog" :source="form" :title="editingId ? 'Edit PNI' : 'New PNI'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="form.name" class="w-full" autofocus />
        </UFormField>
        <UFormField label="Device" :ui="inlineField" required>
          <USelect v-model="form.device_id" :items="deviceItems" class="w-full" />
        </UFormField>
        <UFormField label="Interface" :ui="inlineField" required>
          <USelect v-model="form.interface_id" :items="ifaceItems" class="w-full" />
        </UFormField>
        <UFormField label="Family" :ui="inlineField" required>
          <USelect v-model="form.family" :items="familyItems" class="w-full" />
        </UFormField>
        <UFormField label="Local address" :ui="inlineField" required>
          <UInput v-model="form.local_ip" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Peer address" :ui="inlineField" required>
          <UInput v-model="form.peer_ip" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Remote AS" :ui="inlineField">
          <UInput v-model="form.remote_asn" class="w-full font-mono" />
        </UFormField>
        <UCheckbox v-model="form.enabled" label="Enabled" />
        <template v-if="editingId">
          <h5 class="m-0">Edge ACL</h5>
          <UFormField label="ACL name" :ui="inlineField">
            <UInput v-model="form.acl_name" class="w-full font-mono" />
          </UFormField>
          <UFormField label="Source prefix list" :ui="inlineField">
            <USelect v-model="form.acl_list" :items="listItems" class="w-full" />
          </UFormField>
          <div class="flex gap-2">
            <UButton v-if="canWrite" label="Save ACL" size="sm" variant="outline" @click="saveACL" />
            <UButton v-if="canWrite && acl" label="Delete ACL" size="sm" color="error" variant="ghost" @click="removeACL" />
          </div>
        </template>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="editingId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="remove" />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="save" />
      </div>
    </template>
  </FormModal>
</template>
