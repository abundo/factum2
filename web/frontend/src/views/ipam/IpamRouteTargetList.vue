<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  createRouteTarget,
  deleteRouteTarget,
  listRouteTargets,
  updateRouteTarget,
} from '@/api/ipam'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'IpamRouteTargetList' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'name', desc: false }])

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'tenant', header: 'Tenant' },
  { accessorKey: 'description', header: 'Description' },
  { accessorKey: 'source', header: 'Source' },
]

const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const canWrite = computed(() => authStore.canWrite)
const dialogTitle = computed(() => (editingId.value ? 'Edit route target' : 'New route target'))
const netboxLocked = computed(() => {
  if (!editingId.value) return false
  const row = items.value.find((i) => i.id === editingId.value)
  return !!row && (row.source === 'netbox' || !!row.netbox_id)
})
const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.name, row.tenant, row.description, row.source),
)

function emptyForm() {
  return { name: '', description: '', netbox: authStore.netboxEnabled }
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  return 'neutral'
}

function load() {
  loading.value = true
  error.value = null
  listRouteTargets()
    .then((data) => {
      items.value = data ?? []
    })
    .catch(() => {
      error.value = 'Failed to load route targets.'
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
    name: row.name ?? '',
    description: row.description ?? '',
    netbox: row.source === 'netbox' || !!row.netbox_id,
  }
  dialog.value = true
}

function save() {
  if (!form.value.name.trim()) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  saving.value = true
  const payload = {
    name: form.value.name.trim(),
    description: form.value.description.trim(),
    netbox: !!form.value.netbox || netboxLocked.value,
  }
  const req = editingId.value
    ? updateRouteTarget(editingId.value, payload)
    : createRouteTarget(payload)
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
  const name = form.value.name.trim() || 'route target'
  if (!(await confirmDelete(name))) return
  deleting.value = true
  deleteRouteTarget(editingId.value)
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
        <h4 class="m-0">Route targets</h4>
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
      :empty="
        error ||
        (search && items.length ? 'Nothing matches the search.' : 'No route targets found.')
      "
      :virtualize="{ estimateSize: 46 }"
      sticky
      class="min-h-0 flex-1"
    >
      <template #name-header="{ column }">
        <SortableColumnHeader :column="column" label="Name" />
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
        <UFormField label="Name" required>
          <UInput v-model="form.name" class="w-full font-mono" autofocus />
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
