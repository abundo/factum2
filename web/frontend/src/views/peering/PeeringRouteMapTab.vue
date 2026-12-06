<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  createRouteMap,
  deleteRouteMap,
  getRouteMap,
  listPrefixLists,
  listRouteMaps,
  replaceRouteMapClauses,
  updateRouteMap,
} from '@/api/peering'
import SearchInput from '@/components/SearchInput.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'PeeringRouteMapTab' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()

const items = ref([])
const lists = ref([])
const loading = ref(true)
const error = ref(null)
const sorting = ref([{ id: 'name', desc: false }])
const dialog = ref(false)
const form = ref(emptyForm())
const editingId = ref(null)
const saving = ref(false)
const deleting = ref(false)

const canWrite = computed(() => authStore.canWrite)
const dialogTitle = computed(() => (editingId.value ? 'Edit route map' : 'New route map'))
const { search, filtered } = useSearch(items, (row) => valuesText(row.name, row.family))

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'family', header: 'Family' },
]

const familyItems = [
  { label: 'IPv4', value: 'ipv4' },
  { label: 'IPv6', value: 'ipv6' },
]
const actionItems = [
  { label: 'Permit', value: 'permit' },
  { label: 'Deny', value: 'deny' },
]

const matchItems = computed(() => [
  { label: 'None', value: 'none' },
  ...lists.value
    .filter((list) => list.family === form.value.family)
    .map((list) => ({ label: list.name, value: String(list.id) })),
])

function emptyClause(seq) {
  return { seq: String(seq), action: 'permit', match: 'none', local: '', prepend: '', community: '' }
}

function emptyForm() {
  return { name: '', family: 'ipv4', clauses: [emptyClause(10)] }
}

function load() {
  loading.value = true
  error.value = null
  Promise.all([listRouteMaps(), listPrefixLists()])
    .then(([maps, prefixLists]) => {
      items.value = maps ?? []
      lists.value = prefixLists ?? []
    })
    .catch(() => {
      error.value = 'Failed to load route maps.'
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
  getRouteMap(row.id)
    .then((detail) => {
      editingId.value = detail.id
      const clauses = (detail.clauses ?? []).map((clause) => ({
        seq: String(clause.seq),
        action: clause.action,
        match: clause.match_prefix_list_id ? String(clause.match_prefix_list_id) : 'none',
        local: clause.set_local_pref ?? '',
        prepend: clause.set_prepend ?? '',
        community: clause.set_community ?? '',
      }))
      form.value = {
        name: detail.name ?? '',
        family: detail.family ?? 'ipv4',
        clauses: clauses.length ? clauses : [],
      }
      dialog.value = true
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Load failed', description: err?.response?.data?.error })
    })
}

function addClause() {
  const seqs = form.value.clauses.map((clause) => Number(clause.seq) || 0)
  const next = Math.max(0, ...seqs) + 10
  form.value.clauses.push(emptyClause(next))
}

function optInt(value, label) {
  if (value === '' || value == null) return null
  const n = Number(value)
  if (!Number.isInteger(n)) throw new Error(`${label} must be a whole number`)
  return n
}

function save() {
  let clauses
  try {
    clauses = form.value.clauses.map((clause) => {
      const seq = optInt(clause.seq, 'Seq')
      if (seq == null) throw new Error('Seq is required')
      return {
        seq,
        action: clause.action,
        match_prefix_list_id: clause.match && clause.match !== 'none' ? Number(clause.match) : null,
        set_local_pref: optInt(clause.local, 'Local pref'),
        set_prepend: optInt(clause.prepend, 'Prepend'),
        set_community: clause.community.trim(),
      }
    })
  } catch (err) {
    toast.add({ color: 'error', title: err.message })
    return
  }
  saving.value = true
  const body = { name: form.value.name.trim(), family: form.value.family }
  const req = editingId.value ? updateRouteMap(editingId.value, body) : createRouteMap(body)
  req
    .then((row) => {
      const id = editingId.value || row.id
      editingId.value = id
      return replaceRouteMapClauses(id, clauses)
    })
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Save failed', description: err?.response?.data?.error })
    })
    .finally(() => {
      saving.value = false
    })
}

async function remove() {
  if (!editingId.value) return
  if (!(await confirmDelete(form.value.name))) return
  deleting.value = true
  deleteRouteMap(editingId.value)
    .then(() => {
      dialog.value = false
      load()
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Delete failed', description: err?.response?.data?.error })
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
        <h4 class="m-0">Route maps</h4>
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
      :empty="error || (search && items.length ? 'Nothing matches the search.' : 'No route maps.')"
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
        <div class="flex flex-col gap-3">
          <div v-for="(clause, index) in form.clauses" :key="index" class="rounded-md border border-default p-3">
            <div class="mb-2 flex items-center justify-between">
              <span class="text-sm font-medium">Clause {{ index + 1 }}</span>
              <UButton
                v-if="canWrite"
                icon="i-lucide-x"
                variant="ghost"
                color="neutral"
                size="xs"
                @click="form.clauses.splice(index, 1)"
              />
            </div>
            <div class="grid gap-3 sm:grid-cols-2">
              <UFormField label="Seq">
                <UInput v-model="clause.seq" class="w-full" />
              </UFormField>
              <UFormField label="Action">
                <USelect v-model="clause.action" :items="actionItems" class="w-full" />
              </UFormField>
              <UFormField label="Match prefix list" class="sm:col-span-2">
                <USelect v-model="clause.match" :items="matchItems" class="w-full" />
              </UFormField>
              <UFormField label="Local pref">
                <UInput v-model="clause.local" class="w-full" />
              </UFormField>
              <UFormField label="Prepend">
                <UInput v-model="clause.prepend" class="w-full" />
              </UFormField>
              <UFormField label="Community" class="sm:col-span-2" help="ASN:value">
                <UInput v-model="clause.community" class="w-full font-mono" />
              </UFormField>
            </div>
          </div>
          <UButton
            v-if="canWrite"
            label="Add clause"
            icon="i-lucide-plus"
            color="neutral"
            variant="outline"
            size="sm"
            class="self-start"
            @click="addClause"
          />
        </div>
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
        <UButton v-if="canWrite" label="Save" icon="i-lucide-check" :loading="saving" @click="save" />
      </div>
    </template>
  </FormModal>
</template>
