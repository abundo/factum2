<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  createAlarmTimeperiod,
  deleteAlarmTimeperiod,
  getAlarmTimeperiods,
  updateAlarmTimeperiod,
} from '@/api/dcim'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'AlarmTimeperiodList' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'sort_order', desc: false }])
const { search, filtered } = useSearch(items, (row) => valuesText(row.label, row.value, row.source))

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'label', header: 'Label' },
  { accessorKey: 'value', header: 'Value' },
  { accessorKey: 'source', header: 'Source' },
]

const dialog = ref(false)
const form = ref({ value: '', label: '' })
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const canWrite = computed(() => authStore.canWrite)
const netboxOn = computed(() => authStore.netboxEnabled)
const dialogTitle = computed(() => (editingId.value ? 'Edit alarm timeperiod' : 'New alarm timeperiod'))
const editingLocal = computed(() => {
  if (!editingId.value) return true
  return items.value.find((i) => i.id === editingId.value)?.source !== 'netbox'
})
const canEdit = computed(() => canWrite.value && !netboxOn.value && editingLocal.value)

function load() {
  loading.value = true
  error.value = null
  getAlarmTimeperiods()
    .then((data) => {
      items.value = data ?? []
    })
    .catch(() => {
      error.value = 'Failed to load alarm timeperiods.'
    })
    .finally(() => {
      loading.value = false
    })
}

function openNew() {
  editingId.value = null
  form.value = { value: '', label: '' }
  dialog.value = true
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  if (source === 'netbox') return 'neutral'
  return 'neutral'
}

function openEdit(row) {
  editingId.value = row.id
  form.value = { value: row.value ?? '', label: row.label ?? '' }
  dialog.value = true
}

function save() {
  if (!form.value.value.trim()) {
    toast.add({ color: 'error', title: 'Value is required' })
    return
  }
  saving.value = true
  const payload = {
    value: form.value.value.trim(),
    label: form.value.label.trim() || form.value.value.trim(),
  }
  const req = editingId.value
    ? updateAlarmTimeperiod(editingId.value, payload)
    : createAlarmTimeperiod(payload)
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
  const row = items.value.find((i) => i.id === editingId.value)
  if (!row) return
  if (!(await confirmDelete(`alarm timeperiod ${row.label || row.value}`))) return
  deleting.value = true
  deleteAlarmTimeperiod(row.id)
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
        <h4 class="m-0">Alarm timeperiods</h4>
        <UButton
          v-if="canWrite && !netboxOn"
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
        (search && items.length ? 'Nothing matches the search.' : 'No alarm timeperiods found.')
      "
      :virtualize="{ estimateSize: 46 }"
      sticky
      class="min-h-0 flex-1"
    >
      <template #label-header="{ column }">
        <SortableColumnHeader :column="column" label="Label" />
      </template>
      <template #value-header="{ column }">
        <SortableColumnHeader :column="column" label="Value" />
      </template>
      <template #source-header="{ column }">
        <SortableColumnHeader :column="column" label="Source" />
      </template>
      <template #value-cell="{ row }">
        <span class="font-mono">{{ row.original.value }}</span>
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
        <p v-if="netboxOn" class="text-sm text-muted m-0">
          These choices come from the NetBox alarm_timeperiod field. A full sync updates this list.
        </p>
        <UFormField label="Label">
          <UInput v-model="form.label" class="w-full" autofocus :disabled="!canEdit" />
        </UFormField>
        <UFormField
          label="Value"
          help="Stored on the template and copied onto the port."
        >
          <UInput v-model="form.value" class="w-full font-mono" :disabled="!canEdit" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="editingId && canEdit"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deleting"
          @click="remove"
        />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton
          v-if="canEdit"
          label="Save"
          icon="i-lucide-check"
          :loading="saving"
          @click="save"
        />
      </div>
    </template>
  </FormModal>
</template>
