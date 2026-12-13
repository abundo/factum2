<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MetricChart from '@/components/monitoring/MetricChart.vue'
import {
  exportMetricsCSV,
  getResourceDashboard,
  getResourceSLA,
  getResourceStatus,
} from '@/api/monitoring'
import { useToast } from '@nuxt/ui/composables'

defineOptions({ name: 'ResourceDashboardPage' })

const route = useRoute()
const router = useRouter()
const toast = useToast()

const kind = computed(() => String(route.params.kind || ''))
const id = computed(() => String(route.params.id || ''))

const loading = ref(true)
const error = ref(null)
const doc = ref(null)
const status = ref(null)
const sla = ref(null)
const rangePreset = ref('6h')
let timer = null

const range = computed(() => {
  const end = new Date()
  const hours = rangePreset.value === '24h' ? 24 : rangePreset.value === '1h' ? 1 : 6
  const start = new Date(end.getTime() - hours * 3600 * 1000)
  return { start: start.toISOString(), end: end.toISOString() }
})

const panels = computed(() => doc.value?.document?.panels ?? [])
const title = computed(() => {
  const k = kind.value
  const label = k ? k.charAt(0).toUpperCase() + k.slice(1) : 'Resource'
  return `${label} #${id.value}`
})

async function load() {
  loading.value = true
  try {
    const [dash, st] = await Promise.all([
      getResourceDashboard(kind.value, id.value),
      getResourceStatus(kind.value, id.value).catch(() => null),
    ])
    doc.value = dash
    status.value = st
    error.value = null
    await loadSLA()
  } catch {
    error.value = 'Failed to load resource dashboard.'
  } finally {
    loading.value = false
  }
}

async function loadSLA() {
  try {
    sla.value = await getResourceSLA(kind.value, id.value, {
      start: range.value.start,
      end: range.value.end,
      raw: '1',
    })
  } catch {
    sla.value = null
  }
}

async function exportCSV() {
  const p = panels.value.find((x) => x.query?.source !== 'hard_state')
  if (!p) {
    toast.add({ color: 'warning', title: 'No metric panel to export' })
    return
  }
  try {
    const blob = await exportMetricsCSV({
      source: p.query.source,
      metric: p.query.metric,
      resource_kind: p.query.resourceKind || kind.value,
      resource_id: p.query.resourceId || Number(id.value),
      start: range.value.start,
      end: range.value.end,
    })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${kind.value}-${id.value}.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch (e) {
    toast.add({ color: 'error', title: 'CSV export failed', description: e.response?.data?.error })
  }
}

watch(rangePreset, () => loadSLA())
watch(() => [kind.value, id.value], load)

onMounted(() => {
  load()
  timer = setInterval(loadSLA, 30000)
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
          @click="router.back()"
        />
        <h4 class="m-0">{{ title }}</h4>
        <InfoPopover label="About resource graphs">
          <ul>
            <li>Built-in panels for this resource (M6). Apache ECharts.</li>
            <li>Availability from durable hard-state intervals, not sparse averages.</li>
            <li>Native history from cutover only — no legacy import or history links.</li>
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
        />
        <UButton size="sm" variant="outline" @click="exportCSV">CSV</UButton>
      </div>
    </div>

    <div v-if="sla" class="mb-3 text-sm flex flex-wrap gap-4 text-muted">
      <span>
        Observed:
        <strong class="text-default">{{ ((sla.observed_availability || 0) * 100).toFixed(3) }}%</strong>
      </span>
      <span>
        Conservative:
        <strong class="text-default">{{ ((sla.conservative_availability || 0) * 100).toFixed(3) }}%</strong>
      </span>
      <span>
        Coverage:
        <strong class="text-default">{{ ((sla.coverage || 0) * 100).toFixed(1) }}%</strong>
      </span>
      <span v-if="sla.label_gaps?.length" class="text-amber-700 dark:text-amber-400">
        {{ sla.label_gaps.join(' · ') }}
      </span>
    </div>
    <div v-if="status?.checks?.length" class="mb-3 text-xs text-muted">
      Checks:
      <span v-for="c in status.checks" :key="c.id" class="mr-2">
        {{ c.check_type }}={{ c.perspectives?.[0]?.hard_state || status.summary?.worst_state || '?' }}
      </span>
    </div>

    <div v-if="error" class="text-error">{{ error }}</div>
    <div v-else-if="loading" class="text-muted">Loading…</div>
    <div v-else class="flex flex-wrap gap-2 overflow-auto content-start">
      <div
        v-for="p in panels"
        :key="p.id"
        class="min-h-40 box-border"
        :style="{
          width: `calc(${(Math.min(Math.max(p.grid?.w || 12, 4), 24) / 24) * 100}% - 0.5rem)`,
        }"
      >
        <MetricChart :panel="p" :range="range" :sla="sla" />
      </div>
    </div>
  </div>
</template>
