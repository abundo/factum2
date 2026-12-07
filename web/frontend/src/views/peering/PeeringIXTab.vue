<script setup>
import { computed, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { getDevices } from '@/api/devices'
import {
  createIX,
  createIXAttachment,
  createIXLAN,
  deleteIX,
  deleteIXAttachment,
  deleteIXLAN,
  listIX,
  listIXAttachments,
  listIXLANs,
  listPrefixLists,
  listRouteMaps,
  updateIX,
} from '@/api/peering'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringIXTab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const canWrite = computed(() => authStore.canWrite)

const items = ref([])
const lans = ref([])
const attachments = ref([])
const devices = ref([])
const lists = ref([])
const maps = ref([])
const loading = ref(true)
const error = ref(null)
const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)
const lanForm = ref({ prefix4: '', prefix6: '', rs_asn: '' })
const attForm = ref({ lan_id: '', device_id: '', interface_id: '', local_ip4: '', local_ip6: '' })

const { search, filtered } = useSearch(items, (row) => valuesText(row.name, row.slug))
const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'slug', header: 'Slug' },
  { id: 'enabled', header: 'Enabled' },
]

const policyItems = computed(() => {
  const out = [{ label: 'None', value: 'none' }]
  for (const row of lists.value) out.push({ label: `Prefix list ${row.name}`, value: `prefix_list:${row.id}` })
  for (const row of maps.value) out.push({ label: `Route map ${row.name}`, value: `route_map:${row.id}` })
  return out
})
const deviceItems = computed(() =>
  devices.value.map((row) => ({ label: row.name || `Device ${row.id}`, value: String(row.id) })),
)
const ifaceItems = computed(() => {
  const device = devices.value.find((row) => String(row.id) === attForm.value.device_id)
  return (device?.interfaces ?? []).map((row) => ({ label: row.name, value: String(row.id) }))
})
const lanItems = computed(() =>
  lans.value.map((row) => ({
    label: [row.prefix4, row.prefix6].filter(Boolean).join(' ') || `LAN ${row.id}`,
    value: String(row.id),
  })),
)

function emptyForm() {
  return { name: '', slug: '', enabled: true, import_policy: 'none', export_policy: 'none' }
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
  Promise.all([listIX(), listPrefixLists(), listRouteMaps(), getDevices({ include: 'interfaces' })])
    .then(([rows, listRows, mapRows, deviceRows]) => {
      items.value = rows ?? []
      lists.value = listRows ?? []
      maps.value = mapRows ?? []
      devices.value = deviceRows ?? []
    })
    .catch(() => {
      error.value = 'Failed to load internet exchanges.'
    })
    .finally(() => {
      loading.value = false
    })
}

function loadDetail(id) {
  listIXLANs(id)
    .then(async (rows) => {
      lans.value = rows ?? []
      const atts = []
      for (const lan of lans.value) {
        const found = await listIXAttachments(lan.id)
        for (const row of found ?? []) atts.push({ ...row, lan_id: lan.id })
      }
      attachments.value = atts
    })
    .catch((err) => fail(err, 'Load failed'))
}

function openNew() {
  editingId.value = null
  form.value = emptyForm()
  lans.value = []
  attachments.value = []
  dialog.value = true
}
function openEdit(row) {
  editingId.value = row.id
  form.value = {
    name: row.name,
    slug: row.slug,
    enabled: row.enabled,
    import_policy: policyValue(row.import_policy_kind, row.import_policy_id),
    export_policy: policyValue(row.export_policy_kind, row.export_policy_id),
  }
  dialog.value = true
  loadDetail(row.id)
}
function save() {
  const imp = policyPayload(form.value.import_policy)
  const exp = policyPayload(form.value.export_policy)
  const body = {
    name: form.value.name.trim(),
    slug: form.value.slug.trim(),
    enabled: !!form.value.enabled,
    import_policy_kind: imp.kind,
    import_policy_id: imp.id,
    export_policy_kind: exp.kind,
    export_policy_id: exp.id,
  }
  saving.value = true
  const req = editingId.value ? updateIX(editingId.value, body) : createIX(body)
  req
    .then((row) => {
      editingId.value = row.id
      load()
      loadDetail(row.id)
      toast.add({ color: 'success', title: 'Saved', duration: 2000 })
    })
    .catch((err) => fail(err, 'Save failed'))
    .finally(() => {
      saving.value = false
    })
}
async function remove() {
  if (!editingId.value || !(await confirmDelete(form.value.name))) return
  deleting.value = true
  deleteIX(editingId.value)
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => fail(err, 'Delete failed'))
    .finally(() => {
      deleting.value = false
    })
}
function addLan() {
  if (!editingId.value) return
  const rs = lanForm.value.rs_asn === '' ? null : Number(lanForm.value.rs_asn)
  createIXLAN(editingId.value, {
    prefix4: lanForm.value.prefix4.trim(),
    prefix6: lanForm.value.prefix6.trim(),
    rs_asn: Number.isInteger(rs) ? rs : null,
  })
    .then(() => {
      lanForm.value = { prefix4: '', prefix6: '', rs_asn: '' }
      loadDetail(editingId.value)
    })
    .catch((err) => fail(err, 'LAN save failed'))
}
function removeLan(id) {
  deleteIXLAN(id)
    .then(() => loadDetail(editingId.value))
    .catch((err) => fail(err, 'Delete failed'))
}
function addAttachment() {
  createIXAttachment(Number(attForm.value.lan_id), {
    device_id: Number(attForm.value.device_id),
    interface_id: Number(attForm.value.interface_id),
    local_ip4: attForm.value.local_ip4.trim(),
    local_ip6: attForm.value.local_ip6.trim(),
  })
    .then(() => {
      attForm.value = { lan_id: attForm.value.lan_id, device_id: '', interface_id: '', local_ip4: '', local_ip6: '' }
      loadDetail(editingId.value)
    })
    .catch((err) => fail(err, 'Attachment save failed'))
}
function removeAttachment(id) {
  deleteIXAttachment(id)
    .then(() => loadDetail(editingId.value))
    .catch((err) => fail(err, 'Delete failed'))
}
function deviceName(id) {
  return devices.value.find((row) => row.id === id)?.name || id
}

useReloadWhenActive(() => props.active, load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="mb-4 flex shrink-0 flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h4 class="m-0">Internet exchanges</h4>
        <UButton v-if="canWrite" label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openNew" />
      </div>
      <SearchInput v-model="search" />
    </div>
    <UTable
      :data="filtered"
      :columns="columns"
      :loading="loading"
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No internet exchanges.')"
      sticky
      class="min-h-0 flex-1"
    >
      <template #actions-cell="{ row }">
        <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openEdit(row.original)" />
      </template>
      <template #enabled-cell="{ row }">{{ row.original.enabled ? 'Yes' : 'No' }}</template>
    </UTable>
  </div>

  <FormModal v-model:open="dialog" :source="form" :title="editingId ? 'Edit internet exchange' : 'New internet exchange'">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="form.name" class="w-full" autofocus />
        </UFormField>
        <UFormField label="Slug" :ui="inlineField" required>
          <UInput v-model="form.slug" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Import" :ui="inlineField">
          <USelect v-model="form.import_policy" :items="policyItems" class="w-full" />
        </UFormField>
        <UFormField label="Export" :ui="inlineField">
          <USelect v-model="form.export_policy" :items="policyItems" class="w-full" />
        </UFormField>
        <UCheckbox v-model="form.enabled" label="Enabled" />
        <template v-if="editingId">
          <h5 class="m-0">LANs</h5>
          <p v-for="lan in lans" :key="lan.id" class="m-0 flex items-center gap-2 font-mono text-sm">
            <span>{{ lan.prefix4 || '—' }} {{ lan.prefix6 || '' }}</span>
            <UButton v-if="canWrite" icon="i-lucide-trash" size="xs" color="error" variant="ghost" @click="removeLan(lan.id)" />
          </p>
          <div v-if="canWrite" class="grid grid-cols-2 gap-2">
            <UInput v-model="lanForm.prefix4" placeholder="192.0.2.0/24" class="font-mono" />
            <UInput v-model="lanForm.prefix6" placeholder="2001:db8::/64" class="font-mono" />
          </div>
          <UButton v-if="canWrite" label="Add LAN" size="sm" variant="outline" @click="addLan" />
          <h5 class="m-0">Attachments</h5>
          <p v-for="att in attachments" :key="att.id" class="m-0 flex items-center gap-2 text-sm">
            <span>{{ deviceName(att.device_id) }} {{ att.local_ip4 || att.local_ip6 }}</span>
            <UButton v-if="canWrite" icon="i-lucide-trash" size="xs" color="error" variant="ghost" @click="removeAttachment(att.id)" />
          </p>
          <UFormField v-if="canWrite" label="LAN" :ui="inlineField">
            <USelect v-model="attForm.lan_id" :items="lanItems" class="w-full" />
          </UFormField>
          <UFormField v-if="canWrite" label="Device" :ui="inlineField">
            <USelect v-model="attForm.device_id" :items="deviceItems" class="w-full" />
          </UFormField>
          <UFormField v-if="canWrite" label="Interface" :ui="inlineField">
            <USelect v-model="attForm.interface_id" :items="ifaceItems" class="w-full" />
          </UFormField>
          <div v-if="canWrite" class="grid grid-cols-2 gap-2">
            <UInput v-model="attForm.local_ip4" placeholder="Local IPv4" class="font-mono" />
            <UInput v-model="attForm.local_ip6" placeholder="Local IPv6" class="font-mono" />
          </div>
          <UButton v-if="canWrite" label="Add attachment" size="sm" variant="outline" @click="addAttachment" />
        </template>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton v-if="editingId && canWrite" label="Delete" icon="i-lucide-trash" color="error" variant="ghost" :loading="deleting" @click="remove" />
        <UButton class="ms-auto" label="Close" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="save" />
      </div>
    </template>
  </FormModal>
</template>
