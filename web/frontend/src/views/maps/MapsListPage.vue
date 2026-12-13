<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { createMap, getMaps } from '@/api/maps'
import FormModal from '@/components/FormModal.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'MapsListPage' })

const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()
const canWrite = computed(() => authStore.canWrite)

const items = ref([])
const loading = ref(true)
const error = ref(null)
const dialog = ref(false)
const saving = ref(false)
const form = ref({ name: '' })

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.name, row.mode, row.current_revision),
)

function load() {
  loading.value = true
  getMaps()
    .then((rows) => {
      items.value = rows ?? []
      error.value = null
    })
    .catch(() => {
      error.value = 'Failed to load maps.'
    })
    .finally(() => {
      loading.value = false
    })
}

function openNew() {
  form.value = { name: '' }
  dialog.value = true
}

function save() {
  const name = form.value.name?.trim()
  if (!name) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  saving.value = true
  createMap({ name })
    .then((row) => {
      dialog.value = false
      router.push(`/maps/${row.id}`)
    })
    .catch((err) => toast.add({ color: 'error', title: 'Create failed', description: errMsg(err) }))
    .finally(() => {
      saving.value = false
    })
}

onMounted(load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex items-center gap-2">
        <h4 class="m-0">Weathermaps</h4>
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
    <div class="mb-3">
      <InfoPopover label="About weathermaps">
        <ul>
          <li>Shared logical topology documents, not the geographic network map.</li>
          <li>Adding devices does not import inventory cables — draw links on the map.</li>
          <li>Layout edits never change inventory cables or devices.</li>
        </ul>
      </InfoPopover>
    </div>
    <div v-if="error" class="text-error">{{ error }}</div>
    <div v-else-if="loading" class="text-muted">Loading…</div>
    <ul v-else class="flex flex-col gap-2 overflow-auto">
      <li v-for="m in filtered" :key="m.id" class="flex items-stretch gap-1">
        <button
          class="min-w-0 flex-1 text-left px-3 py-2 rounded border border-default hover:bg-elevated"
          type="button"
          @click="router.push(`/maps/${m.id}`)"
        >
          <div class="font-medium">{{ m.name }}</div>
          <div class="text-sm text-muted">revision {{ m.current_revision }} · {{ m.mode }}</div>
        </button>
        <UButton
          v-if="canWrite"
          icon="i-lucide-pencil"
          variant="outline"
          size="sm"
          class="shrink-0 self-center"
          aria-label="Open map editor"
          @click="router.push(`/maps/${m.id}?mode=edit`)"
        />
      </li>
      <li v-if="!filtered.length" class="text-muted text-sm">
        {{ search && items.length ? 'Nothing matches the search.' : 'No weathermaps yet.' }}
      </li>
    </ul>
  </div>

  <FormModal v-model:open="dialog" :source="form" title="New weathermap">
    <template #body>
      <UFormField label="Name">
        <UInput v-model="form.name" class="w-full" autofocus />
      </UFormField>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" label="Cancel" variant="ghost" @click="close" />
        <UButton label="Create" :loading="saving" @click="save" />
      </div>
    </template>
  </FormModal>
</template>
