<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  getOxidizedConfig,
  getOxidizedDiff,
  getOxidizedNodes,
  getOxidizedVersion,
  getOxidizedVersions,
} from '@/api/oxidized'
import SearchInput from '@/components/SearchInput.vue'
import {
  apiError,
  describeOxidizedFailure,
  formatOxidizedAge,
  formatOxidizedTime,
  nodeKey,
  nodeMatches,
  statusColor,
  statusHint,
  statusLabel,
} from '@/utils/oxidized'
import { useSearch, valuesText } from '@/utils/search'

const props = defineProps({
  // Already-resolved Oxidized node (Oxidized browser).
  node: { type: Object, default: null },
  // Factum device name to look up when the caller only has a device row
  // (DeviceList). Ignored when `node` is set.
  nodeName: { type: String, default: '' },
})

const toast = useToast()

const PARENT_OID = '__parent__'

const resolved = ref(null)
const resolving = ref(false)
const resolveError = ref(null)

const shown = computed(() => props.node || resolved.value)

const tab = ref('config')
const tabItems = [
  { label: 'Config', value: 'config', slot: 'config' },
  { label: 'Versions', value: 'versions', slot: 'versions' },
]

const configText = ref('')
const configLoading = ref(false)
const configError = ref(null)
const configSearch = ref('')
const configMatchIndex = ref(0)
const configPre = ref(null)

const versions = ref([])
const versionsLoading = ref(false)
const versionsError = ref(null)
const oidNew = ref('')
const oidOld = ref(PARENT_OID)

const versionText = ref('')
const versionLoading = ref(false)
const versionError = ref(null)

const diff = ref(null)
const diffLoading = ref(false)
const diffError = ref(null)

const versionColumns = [
  { id: 'pick', header: '' },
  { accessorKey: 'date', header: 'Date' },
  { id: 'age', header: 'Age' },
  { accessorKey: 'author', header: 'Author' },
  { accessorKey: 'message', header: 'Message' },
  { accessorKey: 'oid', header: 'Commit' },
]

const { search: versionSearch, filtered: filteredVersions } = useSearch(versions, (row) =>
  valuesText(
    formatOxidizedTime(row.date || row.time),
    formatOxidizedAge(row.date || row.time),
    row.author?.name,
    row.message,
    row.oid,
  ),
)

function versionOptionLabel(version) {
  const when = version.date || version.time
  const oid = (version.oid || '').slice(0, 8)
  return `${formatOxidizedTime(when)} · ${formatOxidizedAge(when)} (${oid})`
}

function resetContent() {
  tab.value = 'config'
  configSearch.value = ''
  configMatchIndex.value = 0
  versionSearch.value = ''
  oidNew.value = ''
  oidOld.value = PARENT_OID
  configText.value = ''
  configError.value = null
  versions.value = []
  versionsError.value = null
  versionText.value = ''
  versionError.value = null
  diff.value = null
  diffError.value = null
  resolved.value = null
  resolveError.value = null
}

function loadShownNode() {
  resetContent()
  if (props.node) {
    loadConfig(props.node)
    return
  }
  const want = (props.nodeName || '').trim()
  if (!want) {
    resolveError.value = 'No Oxidized node specified.'
    return
  }
  resolving.value = true
  getOxidizedNodes()
    .then((data) => {
      const match = (data ?? []).find((n) => nodeMatches(n, want))
      if (!match) {
        resolveError.value = `Device "${want}" is not in Oxidized.`
        return
      }
      resolved.value = match
      loadConfig(match)
    })
    .catch((err) => {
      resolveError.value = apiError(err, 'Failed to load Oxidized nodes.')
    })
    .finally(() => {
      resolving.value = false
    })
}

function loadConfig(node) {
  configLoading.value = true
  configError.value = null
  getOxidizedConfig(nodeKey(node))
    .then((data) => {
      configText.value = data?.config ?? ''
    })
    .catch((err) => {
      configError.value = apiError(err, 'Failed to load configuration.')
    })
    .finally(() => {
      configLoading.value = false
    })
}

function loadVersions(node) {
  versionsLoading.value = true
  versionsError.value = null
  getOxidizedVersions(nodeKey(node))
    .then((data) => {
      versions.value = data ?? []
      if (versions.value.length > 0 && !oidNew.value) {
        oidNew.value = versions.value[0].oid
        oidOld.value = versions.value[1]?.oid ?? PARENT_OID
      }
    })
    .catch((err) => {
      versionsError.value = apiError(err, 'Failed to load versions.')
      versions.value = []
    })
    .finally(() => {
      versionsLoading.value = false
    })
}

function loadVersionBlob() {
  if (!shown.value || !oidNew.value) {
    return
  }
  versionLoading.value = true
  versionError.value = null
  versionText.value = ''
  getOxidizedVersion(nodeKey(shown.value), oidNew.value)
    .then((data) => {
      versionText.value = data?.config ?? ''
    })
    .catch((err) => {
      versionError.value = apiError(err, 'Failed to load version.')
    })
    .finally(() => {
      versionLoading.value = false
    })
}

function loadDiff() {
  if (!shown.value || !oidNew.value) {
    return
  }
  diffLoading.value = true
  diffError.value = null
  diff.value = null
  getOxidizedDiff(
    nodeKey(shown.value),
    oidNew.value,
    oidOld.value === PARENT_OID ? '' : oidOld.value,
  )
    .then((data) => {
      diff.value = data
    })
    .catch((err) => {
      diffError.value = apiError(err, 'Failed to load diff.')
    })
    .finally(() => {
      diffLoading.value = false
    })
}

watch(
  () => props.node || props.nodeName || null,
  (want) => {
    if (want) {
      loadShownNode()
    }
  },
  { immediate: true },
)

watch(tab, (value) => {
  if (
    value === 'versions' &&
    shown.value &&
    versions.value.length === 0 &&
    !versionsLoading.value
  ) {
    loadVersions(shown.value)
  }
})

watch([oidNew, oidOld], () => {
  if (tab.value === 'versions' && oidNew.value) {
    loadVersionBlob()
    loadDiff()
  }
})

function copyText(text) {
  if (!text) {
    return
  }
  navigator.clipboard
    .writeText(text)
    .then(() => {
      toast.add({ color: 'success', title: 'Copied', duration: 2000 })
    })
    .catch(() => {
      toast.add({ color: 'error', title: 'Copy failed', duration: 3000 })
    })
}

function diffLineClass(line) {
  if (line.startsWith('+++') || line.startsWith('---')) {
    return 'text-muted'
  }
  if (line.startsWith('+')) {
    return 'bg-success/15 text-success'
  }
  if (line.startsWith('-')) {
    return 'bg-error/15 text-error'
  }
  if (line.startsWith('@@')) {
    return 'text-info'
  }
  return ''
}

const configFailure = computed(() =>
  describeOxidizedFailure(shown.value?.status, configError.value, 'config'),
)
const versionsFailure = computed(() =>
  describeOxidizedFailure(shown.value?.status, versionsError.value, 'versions'),
)
const versionFailure = computed(() =>
  describeOxidizedFailure(shown.value?.status, versionError.value, 'version'),
)
const diffFailure = computed(() =>
  describeOxidizedFailure(shown.value?.status, diffError.value, 'diff'),
)

const diffLines = computed(() => {
  const patch = diff.value?.patch
  if (!patch) {
    return []
  }
  return patch.replace(/\n$/, '').split('\n')
})

// Case-insensitive phrase search over the loaded configuration. Each hit
// gets a stable index so Previous and Next can scroll to that mark.
const configView = computed(() => {
  const raw = configText.value || ''
  const lines = raw ? raw.replace(/\n$/, '').split('\n') : []
  const needle = configSearch.value.trim()
  const lowerNeedle = needle.toLowerCase()
  let hit = 0
  const view = lines.map((line) => {
    if (!lowerNeedle) {
      return { parts: [{ text: line, hit: -1 }] }
    }
    if (!line) {
      return { parts: [{ text: ' ', hit: -1 }] }
    }
    const lower = line.toLowerCase()
    const parts = []
    let i = 0
    while (i < line.length) {
      const at = lower.indexOf(lowerNeedle, i)
      if (at < 0) {
        parts.push({ text: line.slice(i), hit: -1 })
        break
      }
      if (at > i) {
        parts.push({ text: line.slice(i, at), hit: -1 })
      }
      parts.push({ text: line.slice(at, at + needle.length), hit })
      hit += 1
      i = at + needle.length
    }
    return { parts }
  })
  return { lines: view, total: hit }
})

function scrollToConfigMatch() {
  nextTick(() => {
    const root = configPre.value
    if (!root) {
      return
    }
    const el = root.querySelector(`[data-hit="${configMatchIndex.value}"]`)
    el?.scrollIntoView({ block: 'center' })
  })
}

watch([() => configSearch.value.trim(), configText], () => {
  configMatchIndex.value = 0
  if (configSearch.value.trim() && configText.value) {
    scrollToConfigMatch()
  }
})

function stepConfigMatch(delta) {
  const total = configView.value.total
  if (!total) {
    return
  }
  configMatchIndex.value = (configMatchIndex.value + delta + total) % total
  scrollToConfigMatch()
}

function onConfigSearchEnter(event) {
  if (!configSearch.value.trim() || !configView.value.total) {
    return
  }
  stepConfigMatch(event.shiftKey ? -1 : 1)
}
</script>

<template>
  <div v-if="resolving" class="flex justify-center p-4">
    <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
  </div>
  <UAlert v-else-if="resolveError" color="error" variant="subtle" :title="resolveError" />
  <div v-else class="flex flex-col gap-3 min-h-0 h-full">
    <div class="flex flex-wrap gap-2 items-center shrink-0">
      <UBadge
        v-if="shown?.status"
        :label="statusLabel(shown.status)"
        :title="statusHint(shown.status) || shown.status"
        :color="statusColor(shown.status)"
        variant="subtle"
      />
      <span class="text-sm text-muted-color">{{ shown?.model }}</span>
      <span v-if="shown?.ip" class="text-sm text-muted-color">{{ shown.ip }}</span>
      <span v-if="shown?.group && shown.group !== 'default'" class="text-sm text-muted-color">
        {{ shown.group }}
      </span>
    </div>

    <UTabs v-model="tab" :items="tabItems" class="min-h-0 flex-1">
      <template #config>
        <div class="flex flex-col gap-2 pt-3 min-h-0">
          <div class="flex flex-wrap gap-2 items-center justify-between">
            <div class="flex flex-wrap gap-2 items-center">
              <SearchInput
                v-model="configSearch"
                size="sm"
                class="w-56"
                placeholder="Search configuration..."
                @keydown.enter="onConfigSearchEnter"
              />
              <span v-if="configSearch.trim()" class="text-sm text-muted-color tabular-nums">
                {{ configView.total ? configMatchIndex + 1 : 0 }} / {{ configView.total }}
              </span>
              <UButton
                icon="i-lucide-chevron-up"
                size="sm"
                variant="outline"
                color="neutral"
                aria-label="Previous match"
                title="Previous match"
                :disabled="!configView.total"
                @click="stepConfigMatch(-1)"
              />
              <UButton
                icon="i-lucide-chevron-down"
                size="sm"
                variant="outline"
                color="neutral"
                aria-label="Next match"
                title="Next match"
                :disabled="!configView.total"
                @click="stepConfigMatch(1)"
              />
            </div>
            <UButton
              label="Copy"
              icon="i-lucide-copy"
              size="sm"
              variant="outline"
              color="neutral"
              :disabled="!configText"
              @click="copyText(configText)"
            />
          </div>
          <div v-if="configLoading" class="flex justify-center p-4">
            <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
          </div>
          <UAlert
            v-else-if="configError"
            color="error"
            variant="subtle"
            :title="configFailure.title"
            :description="configFailure.description"
          />
          <pre
            v-else-if="!configSearch.trim()"
            class="font-mono text-xs overflow-auto max-h-[calc(90vh-260px)] p-3 rounded-md bg-muted whitespace-pre"
            >{{ configText || '(empty)' }}</pre
          >
          <pre
            v-else
            ref="configPre"
            class="font-mono text-xs overflow-auto max-h-[calc(90vh-260px)] p-3 rounded-md bg-muted"
          ><span
              v-for="(line, i) in configView.lines"
              :key="i"
              class="block whitespace-pre"
              ><template v-for="(part, j) in line.parts" :key="j"
                ><mark
                  v-if="part.hit >= 0"
                  :data-hit="part.hit"
                  class="rounded-sm bg-warning/40 text-inherit"
                  :class="part.hit === configMatchIndex ? 'ring-1 ring-warning' : ''"
                  >{{ part.text }}</mark
                ><template v-else>{{ part.text }}</template></template
              ></span
            ></pre>
        </div>
      </template>

      <template #versions>
        <div class="flex flex-col gap-3 pt-3 min-h-0">
          <div v-if="versionsLoading" class="flex justify-center p-4">
            <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
          </div>
          <UAlert
            v-else-if="versionsError"
            color="error"
            variant="subtle"
            :title="versionsFailure.title"
            :description="versionsFailure.description"
          />
          <template v-else>
            <div class="flex flex-wrap gap-2 items-end">
              <div>
                <div class="text-sm font-bold mb-1">New</div>
                <USelect
                  v-model="oidNew"
                  :items="
                    versions.map((v) => ({
                      label: versionOptionLabel(v),
                      value: v.oid,
                    }))
                  "
                  class="min-w-64"
                />
              </div>
              <div>
                <div class="text-sm font-bold mb-1">Old</div>
                <USelect
                  v-model="oidOld"
                  :items="[
                    { label: 'Previous commit', value: PARENT_OID },
                    ...versions.map((v) => ({
                      label: versionOptionLabel(v),
                      value: v.oid,
                    })),
                  ]"
                  class="min-w-64"
                />
              </div>
              <UButton
                label="Copy config"
                icon="i-lucide-copy"
                size="sm"
                variant="outline"
                color="neutral"
                :disabled="!versionText"
                @click="copyText(versionText)"
              />
            </div>

            <SearchInput v-model="versionSearch" size="sm" class="w-56" />
            <UTable
              :data="filteredVersions"
              :columns="versionColumns"
              :empty="
                versionSearch && versions.length ? 'Nothing matches the search.' : 'No versions.'
              "
              class="max-h-48"
            >
              <template #pick-cell="{ row }">
                <UButton
                  label="New"
                  size="xs"
                  variant="outline"
                  color="neutral"
                  @click="oidNew = row.original.oid"
                />
              </template>
              <template #date-cell="{ row }">
                {{ formatOxidizedTime(row.original.date || row.original.time) }}
              </template>
              <template #age-cell="{ row }">
                {{ formatOxidizedAge(row.original.date || row.original.time) }}
              </template>
              <template #author-cell="{ row }">
                {{ row.original.author?.name || '—' }}
              </template>
              <template #oid-cell="{ row }">
                <span class="font-mono text-xs">{{ row.original.oid?.slice(0, 12) }}</span>
              </template>
            </UTable>

            <div class="grid grid-cols-1 lg:grid-cols-2 gap-3 min-h-0">
              <div class="min-h-0">
                <div class="font-semibold mb-2">Version config</div>
                <div v-if="versionLoading" class="flex justify-center p-4">
                  <UIcon name="i-lucide-loader-2" class="size-6 animate-spin" />
                </div>
                <UAlert
                  v-else-if="versionError"
                  color="error"
                  variant="subtle"
                  :title="versionFailure.title"
                  :description="versionFailure.description"
                />
                <pre
                  v-else
                  class="font-mono text-xs overflow-auto max-h-[calc(90vh-470px)] p-3 rounded-md bg-muted whitespace-pre"
                  >{{ versionText || '(empty)' }}</pre
                >
              </div>
              <div class="min-h-0">
                <div class="font-semibold mb-2 flex gap-2 items-center">
                  <span>Diff</span>
                  <UBadge
                    v-if="diff"
                    :label="`+${diff.added ?? 0} / -${diff.removed ?? 0}`"
                    color="neutral"
                    variant="subtle"
                  />
                </div>
                <div v-if="diffLoading" class="flex justify-center p-4">
                  <UIcon name="i-lucide-loader-2" class="size-6 animate-spin" />
                </div>
                <UAlert
                  v-else-if="diffError"
                  color="error"
                  variant="subtle"
                  :title="diffFailure.title"
                  :description="diffFailure.description"
                />
                <div v-else-if="diffLines.length === 0" class="text-muted-color text-sm p-3">
                  No diff available.
                </div>
                <pre
                  v-else
                  class="font-mono text-xs overflow-auto max-h-[calc(90vh-470px)] p-3 rounded-md bg-muted"
                ><span
                    v-for="(line, i) in diffLines"
                    :key="i"
                    class="block whitespace-pre"
                    :class="diffLineClass(line)"
                    >{{ line || ' ' }}</span
                  ></pre>
              </div>
            </div>
          </template>
        </div>
      </template>
    </UTabs>
  </div>
</template>
