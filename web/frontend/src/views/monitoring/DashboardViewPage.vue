<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import MetricChart from '@/components/monitoring/MetricChart.vue'
import PageFormBar from '@/components/PageFormBar.vue'
import { usePageForm } from '@/composables/useFormGuard'
import { exportMetricsCSV, getDashboard, getResourceSLA, saveDashboard } from '@/api/monitoring'
import { useAuthStore } from '@/stores/auth'

defineOptions({ name: 'DashboardViewPage' })

const route = useRoute()
const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()
const canWrite = computed(() => authStore.canWrite)

const loading = ref(true)
const error = ref(null)
const dto = ref(null)
const name = ref('')
const documentJson = ref('')
const editMode = ref(false)
const saving = ref(false)
const rangePreset = ref('6h')
const refreshSec = ref(30)
const slaByPanel = ref({})
let timer = null

const editForm = computed(() => ({ name: name.value, documentJson: documentJson.value }))
const { mark } = usePageForm(editForm)

const range = computed(() => {
  const end = new Date()
  const hours = rangePreset.value === '24h' ? 24 : rangePreset.value === '1h' ? 1 : 6
  const start = new Date(end.getTime() - hours * 3600 * 1000)
  return { start: start.toISOString(), end: end.toISOString() }
})

const panels = computed(() => dto.value?.document?.panels ?? [])

function panelWidth(p) {
  const w = Math.min(Math.max(p.grid?.w || 12, 4), 24)
  return `${(w / 24) * 100}%`
}

function load() {
  loading.value = true
  getDashboard(route.params.id)
    .then((row) => {
      dto.value = row
      name.value = row.name
      documentJson.value = JSON.stringify(row.document, null, 2)
      mark()
      error.value = null
      const refresh = row.document?.time?.refresh || '30s'
      const m = /^(\d+)s$/.exec(refresh)
      refreshSec.value = m ? Number(m[1]) : 0
    })
    .catch(() => {
      error.value = 'Failed to load dashboard.'
    })
    .finally(() => {
      loading.value = false
    })
}

function save() {
  if (!canWrite.value || !dto.value) return
  let doc
  try {
    doc = JSON.parse(documentJson.value)
  } catch {
    toast.add({ color: 'error', title: 'Invalid JSON document' })
    return
  }
  saving.value = true
  saveDashboard(dto.value.id, {
    revision: dto.value.current_revision,
    name: name.value,
    document: doc,
  })
    .then((row) => {
      dto.value = row
      name.value = row.name
      documentJson.value = JSON.stringify(row.document, null, 2)
      mark()
      editMode.value = false
      toast.add({ title: 'Saved' })
    })
    .catch((err) =>
      toast.add({
        color: 'error',
        title: 'Save failed',
        description: err.response?.data?.error,
      }),
    )
    .finally(() => {
      saving.value = false
    })
}

async function exportFirstCSV() {
  const p = panels.value.find((x) => x.query?.source !== 'hard_state')
  if (!p) {
    toast.add({ color: 'warning', title: 'No metric panel to export' })
    return
  }
  try {
    const blob = await exportMetricsCSV({
      source: p.query.source,
      metric: p.query.metric,
      resource_kind: p.query.resourceKind,
      resource_id: p.query.resourceId,
      start: range.value.start,
      end: range.value.end,
    })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${p.id || 'metrics'}.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch (e) {
    toast.add({ color: 'error', title: 'CSV export failed', description: e.response?.data?.error })
  }
}

async function refreshSLA() {
  const next = {}
  for (const p of panels.value) {
    if (p.query?.source !== 'hard_state') continue
    const kind = p.query.resourceKind
    const id = p.query.resourceId
    if (!kind || !id) continue
    try {
      next[p.id] = await getResourceSLA(kind, id, {
        start: range.value.start,
        end: range.value.end,
        raw: '1',
      })
    } catch {
      next[p.id] = null
    }
  }
  slaByPanel.value = next
}

watch(
  () => panels.value,
  () => refreshSLA(),
  { deep: true },
)

onMounted(() => {
  load()
  timer = setInterval(() => {
    if (refreshSec.value > 0 && !editMode.value) refreshSLA()
  }, Math.max(refreshSec.value || 30, 5) * 1000)
})
onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-3 shrink-0">
      <div class="flex items-center gap-2">
        <UButton
          icon="i-lucide-arrow-left"
          variant="ghost"
          size="sm"
          aria-label="Back"
          @click="router.push('/monitoring/dashboards')"
        />
        <h4 v-if="!editMode" class="m-0">{{ name || 'Dashboard' }}</h4>
        <UInput v-else v-model="name" class="w-64" />
        <InfoPopover label="About this dashboard">
          <ul>
            <li>Versioned definition in Postgres. Optimistic concurrency on revision.</li>
            <li>ECharts panels; CSV export for the first metric panel.</li>
          </ul>
        </InfoPopover>
      </div>
      <div class="flex items-center gap-2">
        <USelect
          v-model="rangePreset"
          :items="[
            { label: '1h', value: '1h' },
            { label: '6h', value: '6h' },
            { label: '24h', value: '24h' },
          ]"
          class="w-28"
          @update:model-value="refreshSLA"
        />
        <UButton size="sm" variant="outline" @click="exportFirstCSV">CSV</UButton>
        <UButton
          v-if="canWrite && !editMode"
          size="sm"
          variant="outline"
          icon="i-lucide-pencil"
          @click="editMode = true"
        >
          Edit
        </UButton>
      </div>
    </div>

    <div v-if="error" class="text-error">{{ error }}</div>
    <div v-else-if="loading" class="text-muted">Loading…</div>
    <template v-else>
      <div v-if="editMode" class="flex flex-col min-h-0 flex-1 gap-2">
        <PageFormBar>
          <UButton color="neutral" variant="outline" @click="editMode = false; load()">Cancel</UButton>
          <UButton :loading="saving" @click="save">Save</UButton>
        </PageFormBar>
        <UTextarea v-model="documentJson" class="font-mono text-xs flex-1 min-h-64" :rows="24" />
      </div>
      <div v-else class="flex flex-wrap gap-2 overflow-auto content-start">
        <div
          v-for="p in panels"
          :key="p.id"
          class="min-h-40 box-border px-0"
          :style="{ width: `calc(${panelWidth(p)} - 0.5rem)` }"
        >
          <MetricChart :panel="p" :range="range" :sla="slaByPanel[p.id]" />
        </div>
        <div v-if="!panels.length" class="text-muted w-full py-8">
          No panels. Edit the document JSON to add panels.
        </div>
      </div>
    </template>
  </div>
</template>
