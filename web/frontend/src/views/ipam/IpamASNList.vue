<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { createASN, deleteASN, listASNs, updateASN } from '@/api/ipam'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'IpamASNList' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'asn', desc: false }])

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'asn', header: 'ASN' },
  { accessorKey: 'rir', header: 'RIR' },
  { accessorKey: 'role', header: 'Role' },
  { accessorKey: 'tenant', header: 'Tenant' },
  { accessorKey: 'sites', header: 'Sites' },
  { accessorKey: 'description', header: 'Description' },
  { accessorKey: 'source', header: 'Source' },
]

const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const canWrite = computed(() => authStore.canWrite)
const dialogTitle = computed(() => (editingId.value ? 'Edit ASN' : 'New ASN'))
const netboxLocked = computed(() => {
  if (!editingId.value) return false
  const row = items.value.find((i) => i.id === editingId.value)
  return !!row && (row.source === 'netbox' || !!row.netbox_id)
})
const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.asn, row.rir, row.role, row.tenant, row.sites, row.description, row.source),
)

function emptyForm() {
  return { asn: '', rir: '', role: '', description: '', netbox: authStore.netboxEnabled }
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  return 'neutral'
}

function load() {
  loading.value = true
  error.value = null
  listASNs()
    .then((data) => {
      items.value = data ?? []
    })
    .catch(() => {
      error.value = 'Failed to load ASNs.'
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
  form.value = {
    asn: row.asn ?? '',
    rir: row.rir ?? '',
    role: row.role ?? '',
    description: row.description ?? '',
    netbox: row.source === 'netbox' || !!row.netbox_id,
  }
  dialog.value = true
}

function save() {
  const asn = Number(form.value.asn)
  if (!Number.isInteger(asn) || asn <= 0) {
    toast.add({ color: 'error', title: 'ASN must be a positive number' })
    return
  }
  saving.value = true
  const payload = {
    asn,
    rir: form.value.rir.trim(),
    role: form.value.role.trim(),
    description: form.value.description.trim(),
    netbox: !!form.value.netbox || netboxLocked.value,
  }
  const req = editingId.value ? updateASN(editingId.value, payload) : createASN(payload)
  req
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Save failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      saving.value = false
    })
}

async function remove() {
  if (!editingId.value) return
  if (!(await confirmDelete(`ASN ${form.value.asn}`))) return
  deleting.value = true
  deleteASN(editingId.value)
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Delete failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      deleting.value = false
    })
}

onMounted(load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex items-center gap-2">
        <h4 class="m-0">ASNs</h4>
        <UButton
          v-if="canWrite"
          label="New"
          icon="i-lucide-plus"
          color="neutral"
          size="sm"
          @click="openNew"
        />
      </div>
      <SearchInput v-model="search" />
    </div>

    <UTable
      v-model:sorting="sorting"
      :data="filtered"
      :columns="columns"
      :loading="loading"
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No ASNs found.')"
      :virtualize="{ estimateSize: 46 }"
      sticky
      class="min-h-0 flex-1"
    >
      <template #asn-header="{ column }">
        <SortableColumnHeader :column="column" label="ASN" />
      </template>
      <template #rir-header="{ column }">
        <SortableColumnHeader :column="column" label="RIR" />
      </template>
      <template #source-header="{ column }">
        <SortableColumnHeader :column="column" label="Source" />
      </template>
      <template #source-cell="{ row }">
        <UBadge
          :label="row.original.source || '—'"
          :color="sourceBadgeColor(row.original.source)"
          variant="subtle"
        />
      </template>
      <template #actions-cell="{ row }">
        <UButton
          icon="i-lucide-pencil"
          variant="outline"
          size="sm"
          @click="openEdit(row.original)"
        />
      </template>
    </UTable>
  </div>

  <FormModal v-model:open="dialog" :source="form" :title="dialogTitle">
    <template #body>
      <div class="flex flex-col gap-4">
        <UCheckbox
          v-if="authStore.netboxEnabled || form.netbox"
          v-model="form.netbox"
          :disabled="netboxLocked"
          label="Also create in NetBox"
        />
        <UFormField label="ASN" required>
          <UInput v-model="form.asn" class="w-full font-mono" autofocus />
        </UFormField>
        <UFormField
          label="RIR"
          hint="Required when the ASN is also created in NetBox. The RIR must already exist there."
        >
          <UInput v-model="form.rir" class="w-full" />
        </UFormField>
        <UFormField label="Role">
          <UInput v-model="form.role" class="w-full" />
        </UFormField>
        <UFormField label="Description">
          <UTextarea v-model="form.description" :rows="3" class="w-full" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="editingId && canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deleting"
          @click="remove"
        />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton
          v-if="canWrite"
          label="Save"
          icon="i-lucide-check"
          :loading="saving"
          @click="save"
        />
      </div>
    </template>
  </FormModal>
</template>
