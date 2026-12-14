<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { createDashboard, getDashboards } from '@/api/monitoring'
import SearchInput from '@/components/SearchInput.vue'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'DashboardsListPage' })

const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()
const canWrite = computed(() => authStore.canWrite)

const items = ref([])
const loading = ref(true)
const error = ref(null)
const creating = ref(false)

const { search, filtered } = useSearch(items, (row) => valuesText(row.name, row.slug, row.kind))

function load() {
  loading.value = true
  getDashboards()
    .then((data) => {
      items.value = data.dashboards ?? []
      error.value = null
    })
    .catch(() => {
      error.value = 'Failed to load dashboards.'
    })
    .finally(() => {
      loading.value = false
    })
}

function onCreate() {
  if (!canWrite.value || creating.value) return
  creating.value = true
  createDashboard({ name: 'New dashboard' })
    .then((row) => {
      toast.add({ title: 'Dashboard created' })
      router.push(`/monitoring/dashboards/${row.id}`)
    })
    .catch((err) =>
      toast.add({
        color: 'error',
        title: 'Create failed',
        description: err.response?.data?.error,
      }),
    )
    .finally(() => {
      creating.value = false
    })
}

onMounted(load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex items-center gap-2">
        <h4 class="m-0">Dashboards</h4>
        <UButton
          v-if="canWrite"
          icon="i-lucide-plus"
          size="sm"
          :loading="creating"
          @click="onCreate"
        >
          New
        </UButton>
      </div>
      <SearchInput v-model="search" />
    </div>
    <div class="mb-3">
      <InfoPopover label="About dashboards">
        <ul>
          <li>Lab dashboards (M6). Charts use Apache ECharts — not Grafana import.</li>
          <li>Built-in device / interface / service pages under /monitoring/resources/…</li>
          <li>Native SLA history starts at cutover; no legacy import or history links.</li>
        </ul>
      </InfoPopover>
    </div>
    <div v-if="error" class="text-error">{{ error }}</div>
    <div v-else-if="loading" class="text-muted">Loading…</div>
    <div v-else class="overflow-auto">
      <table class="w-full text-sm">
        <thead>
          <tr class="text-left text-muted border-b border-default">
            <th class="py-2 pr-2 font-medium w-10"></th>
            <th class="py-2 pr-2 font-medium">Name</th>
            <th class="py-2 pr-2 font-medium">Kind</th>
            <th class="py-2 pr-2 font-medium">Revision</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in filtered"
            :key="row.id"
            class="border-b border-default/60 hover:bg-elevated/50 cursor-pointer"
            @click="router.push(`/monitoring/dashboards/${row.id}`)"
          >
            <td class="py-2 pr-2">
              <UButton
                icon="i-lucide-pencil"
                variant="outline"
                size="sm"
                @click.stop="router.push(`/monitoring/dashboards/${row.id}`)"
              />
            </td>
            <td class="py-2 pr-2">{{ row.name }}</td>
            <td class="py-2 pr-2">{{ row.kind }}</td>
            <td class="py-2 pr-2">{{ row.current_revision }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!filtered.length" class="text-muted py-6">
        {{ search && items.length ? 'Nothing matches the search.' : 'No dashboards yet.' }}
      </div>
    </div>
  </div>
</template>
