<script setup>
import { computed, ref } from 'vue'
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
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringPNITab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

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

const { search, filtered } = useSearch(items, (row) => valuesText(row.name, row.peer_ip4, row.peer_ip6, row.remote_asn))
const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { id: 'device', header: 'Device' },
  { id: 'peer', header: 'Peer' },
]
const deviceItems = computed(() =>
  devices.value.map((row) => ({ label: row.name || `Device ${row.id}`, value: String(row.id) })),
)
const ifaceItems = computed(() => {
  const device = devices.value.find((row) => String(row.id) === form.value.device_id)
  return (device?.interfaces ?? []).map((row) => ({ label: row.name, value: String(row.id) }))
})
function listsFor(family) {
  return lists.value
    .filter((row) => row.family === family)
    .map((row) => ({ label: row.name, value: String(row.id) }))
}
const listItems4 = computed(() => listsFor('ipv4'))
const listItems6 = computed(() => listsFor('ipv6'))
function aclFor(family) {
  return acls.value.find((row) => row.pni_id === editingId.value && row.family === family) || null
}

function emptyForm() {
  return {
    name: '',
    device_id: '',
    interface_id: '',
    local_ip4: '',
    peer_ip4: '',
    local_ip6: '',
    peer_ip6: '',
    remote_asn: '',
    enabled: true,
    acl4_name: '',
    acl4_list: '',
    acl6_name: '',
    acl6_list: '',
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
  const v4 = acls.value.find((item) => item.pni_id === row.id && item.family === 'ipv4')
  const v6 = acls.value.find((item) => item.pni_id === row.id && item.family === 'ipv6')
  form.value = {
    name: row.name,
    device_id: String(row.device_id),
    interface_id: String(row.interface_id),
    local_ip4: row.local_ip4 || '',
    peer_ip4: row.peer_ip4 || '',
    local_ip6: row.local_ip6 || '',
    peer_ip6: row.peer_ip6 || '',
    remote_asn: row.remote_asn ?? '',
    enabled: row.enabled,
    acl4_name: v4?.name ?? '',
    acl4_list: v4 ? String(v4.prefix_list_id) : '',
    acl6_name: v6?.name ?? '',
    acl6_list: v6 ? String(v6.prefix_list_id) : '',
  }
  dialog.value = true
}
function save() {
  const remote = form.value.remote_asn === '' ? null : Number(form.value.remote_asn)
  const body = {
    name: form.value.name.trim(),
    device_id: Number(form.value.device_id),
    interface_id: Number(form.value.interface_id),
    local_ip4: form.value.local_ip4.trim(),
    peer_ip4: form.value.peer_ip4.trim(),
    local_ip6: form.value.local_ip6.trim(),
    peer_ip6: form.value.peer_ip6.trim(),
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
function saveACL(family) {
  if (!editingId.value) return
  const name = family === 'ipv6' ? form.value.acl6_name : form.value.acl4_name
  const list = family === 'ipv6' ? form.value.acl6_list : form.value.acl4_list
  const body = {
    name: name.trim(),
    kind: 'edge',
    pni_id: editingId.value,
    family,
    prefix_list_id: Number(list),
  }
  const existing = aclFor(family)
  const req = existing ? updateSpoofACL(existing.id, body) : createSpoofACL(body)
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
function removeACL(family) {
  const existing = aclFor(family)
  if (!existing) return
  deleteSpoofACL(existing.id)
    .then(() => listSpoofACLs())
    .then((rows) => {
      acls.value = rows ?? []
      if (family === 'ipv6') {
        form.value.acl6_name = ''
        form.value.acl6_list = ''
      } else {
        form.value.acl4_name = ''
        form.value.acl4_list = ''
      }
    })
    .catch((err) => fail(err, 'Delete failed'))
}

useReloadWhenActive(() => props.active, load)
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
      <template #peer-cell="{ row }">{{ [row.original.peer_ip4, row.original.peer_ip6].filter(Boolean).join(' ') }}</template>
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
        <UFormField label="Local IPv4" :ui="inlineField" help="Leave a family blank. A family you set needs both addresses.">
          <UInput v-model="form.local_ip4" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Peer IPv4" :ui="inlineField">
          <UInput v-model="form.peer_ip4" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Local IPv6" :ui="inlineField">
          <UInput v-model="form.local_ip6" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Peer IPv6" :ui="inlineField">
          <UInput v-model="form.peer_ip6" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Remote AS" :ui="inlineField">
          <UInput v-model="form.remote_asn" class="w-full font-mono" />
        </UFormField>
        <UCheckbox v-model="form.enabled" label="Enabled" />
        <template v-if="editingId && form.peer_ip4">
          <h5 class="m-0">Edge ACL IPv4</h5>
          <UFormField label="ACL name" :ui="inlineField">
            <UInput v-model="form.acl4_name" class="w-full font-mono" />
          </UFormField>
          <UFormField label="Source prefix list" :ui="inlineField">
            <USelect v-model="form.acl4_list" :items="listItems4" class="w-full" />
          </UFormField>
          <div class="flex gap-2">
            <UButton v-if="canWrite" label="Save ACL" size="sm" variant="outline" @click="saveACL('ipv4')" />
            <UButton v-if="canWrite && aclFor('ipv4')" label="Delete ACL" size="sm" color="error" variant="ghost" @click="removeACL('ipv4')" />
          </div>
        </template>
        <template v-if="editingId && form.peer_ip6">
          <h5 class="m-0">Edge ACL IPv6</h5>
          <UFormField label="ACL name" :ui="inlineField">
            <UInput v-model="form.acl6_name" class="w-full font-mono" />
          </UFormField>
          <UFormField label="Source prefix list" :ui="inlineField">
            <USelect v-model="form.acl6_list" :items="listItems6" class="w-full" />
          </UFormField>
          <div class="flex gap-2">
            <UButton v-if="canWrite" label="Save ACL" size="sm" variant="outline" @click="saveACL('ipv6')" />
            <UButton v-if="canWrite && aclFor('ipv6')" label="Delete ACL" size="sm" color="error" variant="ghost" @click="removeACL('ipv6')" />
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
