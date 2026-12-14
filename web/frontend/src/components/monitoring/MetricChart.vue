<script setup>
import { computed, ref, watch } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart, BarChart, GaugeChart, CustomChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
} from 'echarts/components'
import VChart from 'vue-echarts'
import { queryMetricsRange } from '@/api/monitoring'

use([
  CanvasRenderer,
  LineChart,
  BarChart,
  GaugeChart,
  CustomChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
])

const props = defineProps({
  panel: { type: Object, required: true },
  range: { type: Object, required: true }, // { start, end } ISO strings
  sla: { type: Object, default: null },
})

const loading = ref(false)
const error = ref(null)
const series = ref([])
const unit = ref('')
const warning = ref('')

const isHardState = computed(() => props.panel?.query?.source === 'hard_state')
const isStat = computed(() => props.panel?.type === 'stat')
const isTimeline = computed(() => props.panel?.type === 'state_timeline')
const isArea = computed(() => props.panel?.type === 'area' || props.panel?.type === 'timeseries')

function formatValue(v, u) {
  if (v == null || Number.isNaN(v)) return '—'
  if (u === 'percent') return `${(v * 100).toFixed(3)}%`
  if (u === 'bps') {
    const abs = Math.abs(v)
    if (abs >= 1e9) return `${(v / 1e9).toFixed(2)} Gbps`
    if (abs >= 1e6) return `${(v / 1e6).toFixed(2)} Mbps`
    if (abs >= 1e3) return `${(v / 1e3).toFixed(2)} kbps`
    return `${v.toFixed(0)} bps`
  }
  return String(v)
}

async function load() {
  if (isHardState.value) {
    series.value = []
    unit.value = props.panel.unit || 'percent'
    warning.value = ''
    error.value = null
    return
  }
  loading.value = true
  error.value = null
  try {
    const q = props.panel.query || {}
    const data = await queryMetricsRange({
      source: q.source || 'native',
      metric: q.metric,
      resource_kind: q.resourceKind,
      resource_id: q.resourceId,
      start: props.range.start,
      end: props.range.end,
      rate_window: q.rateWindow || '5m',
    })
    series.value = data.series || []
    unit.value = data.unit || props.panel.unit || ''
    warning.value = data.warning || ''
  } catch (e) {
    error.value = e.response?.data?.error || 'Failed to load series'
    series.value = []
  } finally {
    loading.value = false
  }
}

watch(() => [props.panel, props.range.start, props.range.end], load, { immediate: true, deep: true })

const option = computed(() => {
  if (isHardState.value && isStat.value) {
    const avail = props.sla?.observed_availability ?? null
    return {
      series: [
        {
          type: 'gauge',
          min: 0,
          max: 100,
          progress: { show: true, width: 12 },
          axisLine: { lineStyle: { width: 12 } },
          detail: { formatter: '{value}%', fontSize: 16 },
          data: [{ value: avail == null ? 0 : Number((avail * 100).toFixed(3)) }],
        },
      ],
    }
  }
  if (isHardState.value && isTimeline.value) {
    const intervals = props.sla?.intervals || []
    const colors = { ok: '#16a34a', critical: '#dc2626', warning: '#ca8a04', unknown: '#64748b', stale: '#94a3b8' }
    const data = intervals.map((iv) => ({
      name: iv.state,
      value: [new Date(iv.starts_at).getTime(), new Date(iv.ends_at).getTime(), iv.state],
      itemStyle: { color: colors[iv.state] || '#64748b' },
    }))
    return {
      tooltip: {
        formatter(p) {
          const v = p.data?.value
          if (!v) return ''
          return `${v[2]}<br/>${new Date(v[0]).toISOString()} → ${new Date(v[1]).toISOString()}`
        },
      },
      grid: { left: 48, right: 16, top: 16, bottom: 32 },
      xAxis: { type: 'time' },
      yAxis: { type: 'category', data: ['state'] },
      series: [
        {
          type: 'custom',
          renderItem(params, api) {
            const start = api.coord([api.value(0), 0])
            const end = api.coord([api.value(1), 0])
            const height = 18
            return {
              type: 'rect',
              shape: {
                x: start[0],
                y: start[1] - height / 2,
                width: Math.max(end[0] - start[0], 1),
                height,
              },
              style: api.style(),
            }
          },
          encode: { x: [0, 1], y: 2 },
          data,
        },
      ],
    }
  }
  if (!isArea.value && !isStat.value) {
    return {}
  }
  const lines = (series.value || []).map((s, i) => ({
    name: s.metric?.__name__ || props.panel.query?.metric || `series-${i}`,
    type: 'line',
    areaStyle: props.panel.type === 'area' ? { opacity: 0.2 } : undefined,
    showSymbol: false,
    data: (s.values || []).map((p) => [p.timestamp, p.value]),
  }))
  if (isStat.value) {
    const last = lines[0]?.data?.[lines[0].data.length - 1]?.[1]
    return {
      title: {
        text: formatValue(last, unit.value),
        left: 'center',
        top: 'center',
        textStyle: { fontSize: 28, fontWeight: 600 },
      },
    }
  }
  return {
    tooltip: { trigger: 'axis' },
    grid: { left: 56, right: 16, top: 24, bottom: 40 },
    xAxis: { type: 'time' },
    yAxis: { type: 'value', scale: true },
    dataZoom: [{ type: 'inside' }],
    series: lines,
  }
})
</script>

<template>
  <div class="flex h-full min-h-40 flex-col rounded border border-default bg-default/40 p-2">
    <div class="mb-1 flex items-center justify-between gap-2">
      <div class="text-sm font-medium truncate">{{ panel.title }}</div>
      <div v-if="unit && !isHardState" class="text-xs text-muted">{{ unit }}</div>
    </div>
    <div v-if="loading" class="text-muted text-sm flex-1 flex items-center">Loading…</div>
    <div v-else-if="error" class="text-error text-sm flex-1">{{ error }}</div>
    <div v-else class="flex-1 min-h-0">
      <div v-if="warning" class="text-xs text-muted mb-1">{{ warning }}</div>
      <div
        v-if="isHardState && isStat && sla?.label_gaps?.length"
        class="text-xs text-muted mb-1"
      >
        {{ sla.label_gaps.join(' · ') }}
      </div>
      <VChart class="h-full w-full min-h-32" :option="option" autoresize />
    </div>
  </div>
</template>
