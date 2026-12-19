<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { createIPRange, deleteIPRange, listIPRanges, updateIPRange } from '@/api/ipam'
import FormModal from '@/components/FormModal.vue'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'IpamRangeList' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'start_address', desc: false }])

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'start_address', header: 'Start' },
  { accessorKey: 'end_address', header: 'End' },
  { accessorKey: 'size', header: 'Size' },
  { accessorKey: 'vrf', header: 'VRF' },
  { accessorKey: 'status', header: 'Status' },
  { accessorKey: 'role', header: 'Role' },
  { accessorKey: 'description', header: 'Description' },
  { accessorKey: 'source', header: 'Source' },
]

const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const canWrite = computed(() => authStore.canWrite)
const dialogTitle = computed(() => (editingId.value ? 'Edit IP range' : 'New IP range'))
const netboxLocked = computed(() => {
  if (!editingId.value) return false
  const row = items.value.find((i) => i.id === editingId.value)
  return !!row && (row.source === 'netbox' || !!row.netbox_id)
})
const { search, filtered } = useSearch(items, (row) =>
  valuesText(
    row.start_address,
    row.end_address,
    row.vrf,
    row.status,
    row.role,
    row.description,
    row.tenant,
    row.source,
  ),
)

function emptyForm() {
  return {
    start_address: '',
    end_address: '',
    vrf: '',
    status: 'active',
    role: '',
    description: '',
    comments: '',
    tenant: '',
    mark_populated: false,
    mark_utilized: false,
  }
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  return 'neutral'
}

function load() {
  loading.value = true
  error.value = null
  listIPRanges()
    .then((data) => {
      items.value = data ?? []
    })
    .catch(() => {
      error.value = 'Failed to load IP ranges.'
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
    start_address: row.start_address ?? '',
    end_address: row.end_address ?? '',
    vrf: row.vrf ?? '',
    status: row.status || 'active',
    role: row.role ?? '',
    description: row.description ?? '',
    comments: row.comments ?? '',
    tenant: row.tenant ?? '',
    mark_populated: !!row.mark_populated,
    mark_utilized: !!row.mark_utilized,
  }
  dialog.value = true
}

function save() {
  if (netboxLocked.value) return
  if (!form.value.start_address.trim() || !form.value.end_address.trim()) {
    toast.add({ color: 'error', title: 'Start and end addresses are required' })
    return
  }
  saving.value = true
  const payload = {
    start_address: form.value.start_address.trim(),
    end_address: form.value.end_address.trim(),
    vrf: form.value.vrf.trim(),
    status: form.value.status.trim() || 'active',
    role: form.value.role.trim(),
    description: form.value.description.trim(),
    comments: form.value.comments.trim(),
    tenant: form.value.tenant.trim(),
    mark_populated: !!form.value.mark_populated,
    mark_utilized: !!form.value.mark_utilized,
  }
  const req = editingId.value ? updateIPRange(editingId.value, payload) : createIPRange(payload)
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
  if (!editingId.value || netboxLocked.value) return
  const name = `${form.value.start_address} – ${form.value.end_address}`
  if (!(await confirmDelete(`IP range ${name}`))) return
  deleting.value = true
  deleteIPRange(editingId.value)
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
        <h4 class="m-0">IP ranges</h4>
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
      :empty="error ?? 'No IP ranges found.'"
      sticky
      class="min-h-0 flex-1"
    >
      <template #start_address-header="{ column }">
        <SortableColumnHeader :column="column" label="Start" />
      </template>
      <template #end_address-header="{ column }">
        <SortableColumnHeader :column="column" label="End" />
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
        <UFormField label="Start address">
          <UInput
            v-model="form.start_address"
            class="w-full font-mono"
            :disabled="netboxLocked"
            autofocus
          />
        </UFormField>
        <UFormField label="End address">
          <UInput v-model="form.end_address" class="w-full font-mono" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="VRF">
          <UInput v-model="form.vrf" class="w-full" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="Status">
          <UInput v-model="form.status" class="w-full" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="Role">
          <UInput v-model="form.role" class="w-full" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="Description">
          <UInput v-model="form.description" class="w-full" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="Tenant">
          <UInput v-model="form.tenant" class="w-full" :disabled="netboxLocked" />
        </UFormField>
        <UFormField label="Comments">
          <UTextarea v-model="form.comments" class="w-full" :disabled="netboxLocked" :rows="2" />
        </UFormField>
        <UCheckbox v-model="form.mark_populated" :disabled="netboxLocked" label="Mark populated" />
        <UCheckbox v-model="form.mark_utilized" :disabled="netboxLocked" label="Mark utilized" />
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="editingId && canWrite && !netboxLocked"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deleting"
          @click="remove"
        />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton
          v-if="canWrite && !netboxLocked"
          label="Save"
          icon="i-lucide-check"
          :loading="saving"
          @click="save"
        />
      </div>
    </template>
  </FormModal>
</template>
