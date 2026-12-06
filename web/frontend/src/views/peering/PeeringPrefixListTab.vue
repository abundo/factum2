<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  createPrefixList,
  deletePrefixList,
  fetchPrefixList,
  getPrefixList,
  listPrefixLists,
  replacePrefixEntries,
  updatePrefixList,
} from '@/api/peering'
import InfoPopover from '@/components/InfoPopover.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringPrefixListTab' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'name', desc: false }])
const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)
const fetching = ref(false)

const canWrite = computed(() => authStore.canWrite)
const dialogTitle = computed(() => (editingId.value ? 'Edit prefix list' : 'New prefix list'))
const irr = computed(() => form.value.origin === 'irr')
const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.name, row.family, row.origin, row.as_set, row.max_len, row.accepted_count),
)

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'family', header: 'Family' },
  { accessorKey: 'origin', header: 'Origin' },
  { accessorKey: 'as_set', header: 'AS-SET' },
  { accessorKey: 'max_len', header: 'Max len' },
  { accessorKey: 'accepted_count', header: 'Prefixes' },
]

const familyItems = [
  { label: 'IPv4', value: 'ipv4' },
  { label: 'IPv6', value: 'ipv6' },
]
const originItems = [
  { label: 'Manual', value: 'manual' },
  { label: 'IRR', value: 'irr' },
  { label: 'RPKI (manual)', value: 'rpki_manual' },
]

function emptyForm() {
  return {
    name: '',
    family: 'ipv4',
    origin: 'manual',
    as_set: '',
    max_len: '',
    entries: '',
  }
}

function formatEntries(entries) {
  return (entries ?? [])
    .map((entry) => {
      let line = entry.prefix
      if (entry.ge != null) line += ` ge ${entry.ge}`
      if (entry.le != null) line += ` le ${entry.le}`
      return line
    })
    .join('\n')
}

function parseEntries(text) {
  const lines = text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
  return lines.map((line, index) => {
    const parts = line.split(/\s+/)
    const entry = { prefix: parts[0], ge: null, le: null, seq: (index + 1) * 10 }
    for (let i = 1; i < parts.length; i++) {
      if (parts[i] === 'ge') entry.ge = Number(parts[++i])
      else if (parts[i] === 'le') entry.le = Number(parts[++i])
      else throw new Error(`Cannot read "${line}"`)
    }
    if (entry.ge != null && !Number.isInteger(entry.ge)) throw new Error(`Bad ge in "${line}"`)
    if (entry.le != null && !Number.isInteger(entry.le)) throw new Error(`Bad le in "${line}"`)
    return entry
  })
}

function load() {
  loading.value = true
  error.value = null
  listPrefixLists()
    .then((data) => {
      items.value = data ?? []
    })
    .catch(() => {
      error.value = 'Failed to load prefix lists.'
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
  getPrefixList(row.id)
    .then((detail) => {
      editingId.value = detail.id
      form.value = {
        name: detail.name ?? '',
        family: detail.family ?? 'ipv4',
        origin: detail.origin ?? 'manual',
        as_set: detail.as_set ?? '',
        max_len: detail.max_len ?? '',
        entries: formatEntries(detail.entries),
      }
      dialog.value = true
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Load failed', description: err?.response?.data?.error })
    })
}

function payload() {
  const max = form.value.max_len === '' ? 0 : Number(form.value.max_len)
  return {
    name: form.value.name.trim(),
    family: form.value.family,
    origin: form.value.origin,
    as_set: form.value.as_set.trim(),
    max_len: Number.isInteger(max) ? max : form.value.max_len,
  }
}

function save() {
  let entries = []
  if (!irr.value) {
    try {
      entries = parseEntries(form.value.entries)
    } catch (err) {
      toast.add({ color: 'error', title: err.message })
      return
    }
  }
  saving.value = true
  const body = payload()
  const req = editingId.value
    ? updatePrefixList(editingId.value, body)
    : createPrefixList(body)
  req
    .then((row) => {
      const id = editingId.value || row.id
      editingId.value = id
      if (irr.value) return null
      return replacePrefixEntries(id, entries)
    })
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

function fetchNow() {
  if (!editingId.value) return
  fetching.value = true
  fetchPrefixList(editingId.value)
    .then(() => {
      toast.add({ color: 'success', title: 'IRR fetch queued', duration: 3000 })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Fetch failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      fetching.value = false
    })
}

async function remove() {
  if (!editingId.value) return
  if (!(await confirmDelete(form.value.name))) return
  deleting.value = true
  deletePrefixList(editingId.value)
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
        <h4 class="m-0">Prefix lists</h4>
        <InfoPopover label="About prefix lists">
          Manual and RPKI lists are typed here. An IRR list is filled from a fetch, which leaves a
          pending change until you accept it. bogon-v4 and bogon-v6 are built in and are not
          attached to a session.
        </InfoPopover>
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
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No prefix lists.')"
      sticky
      class="min-h-0 flex-1"
    >
      <template #actions-cell="{ row }">
        <UButton icon="i-lucide-pencil" variant="outline" size="sm" @click="openEdit(row.original)" />
      </template>
    </UTable>
  </div>

  <FormModal v-model:open="dialog" :source="form" :title="dialogTitle">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="form.name" class="w-full font-mono" autofocus />
        </UFormField>
        <UFormField label="Family" :ui="inlineField" required>
          <USelect v-model="form.family" :items="familyItems" class="w-full" :disabled="!!editingId" />
        </UFormField>
        <UFormField label="Origin" :ui="inlineField" required>
          <USelect v-model="form.origin" :items="originItems" class="w-full" />
        </UFormField>
        <UFormField label="AS-SET" :ui="inlineField" :required="irr" help="Required for an IRR list.">
          <UInput v-model="form.as_set" class="w-full font-mono" />
        </UFormField>
        <UFormField label="Max length" :ui="inlineField" help="Empty uses 24 for IPv4 and 48 for IPv6.">
          <UInput v-model="form.max_len" class="w-full" />
        </UFormField>
        <UFormField
          label="Entries"
          :ui="inlineField"
          help="One prefix per line, optional ge and le. Sequence numbers are 10, 20, 30."
        >
          <UTextarea
            v-model="form.entries"
            :rows="8"
            class="w-full font-mono"
            :disabled="irr"
            :placeholder="irr ? 'Entries come from an IRR fetch.' : '192.0.2.0/24 ge 24 le 24'"
          />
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
        <UButton
          v-if="editingId && irr && canWrite"
          label="Fetch"
          icon="i-lucide-download"
          variant="outline"
          :loading="fetching"
          @click="fetchNow"
        />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="save" />
      </div>
    </template>
  </FormModal>
</template>
