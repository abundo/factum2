<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import { usePageForm } from '@/composables/useFormGuard'
import PageFormBar from '@/components/PageFormBar.vue'
import ZoneRecordsTable from '@/components/ZoneRecordsTable.vue'
import {
  deleteDnsZone,
  getDnsZone,
  listDnsTemplates,
  listSOATemplates,
  updateDnsZone,
} from '@/api/dns'
import { triggerSync } from '@/api/jobs'
import { fromApiRecord, toApiRecords, validateZoneRecords } from '@/utils/zoneRecords'
import { formatZoneFile, parseZoneFile } from '@/utils/zoneFile'
import { useLogPanel } from '@/layout/composables/logPanel'

defineOptions({ name: 'DnsZoneDetailPage' })

const toast = useToast()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const { append: appendLog } = useLogPanel()
const loaded = ref(false)
const saving = ref(false)
const deleting = ref(false)
const importInput = ref(null)
const templates = ref([])
const soas = ref([])
const form = reactive({
  name: '',
  type: 'forward',
  dns_template_id: undefined,
  records: [],
  comment: '',
})
const { mark } = usePageForm(form)

const canWrite = computed(() => authStore.canWrite)
const activeTab = ref('records')
const templateItems = computed(() => templates.value.map((s) => ({ label: s.name, value: s.id })))
const selectedTemplate = computed(() =>
  templates.value.find((item) => Number(item.id) === Number(form.dns_template_id)),
)
const selectedSoa = computed(() => {
  const tmpl = selectedTemplate.value
  if (!tmpl) return null
  return soas.value.find((s) => Number(s.id) === Number(tmpl.soa_template_id)) || null
})
const selectedNameservers = computed(() => selectedTemplate.value?.nameservers || [])

const typeItems = [
  { label: 'Forward', value: 'forward' },
  { label: 'Reverse IPv4', value: 'reverse4' },
  { label: 'Reverse IPv6', value: 'reverse6' },
]
const typeLabel = computed(
  () => typeItems.find((item) => item.value === form.type)?.label || form.type,
)
const tabItems = [
  { label: 'Zone info', value: 'info', slot: 'info' },
  { label: 'SOA', value: 'soa', slot: 'soa' },
  { label: 'Records', value: 'records', slot: 'records' },
]

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function recordT(key, params) {
  const strings = {
    'zoneRecords.nameRequired': 'Name is required',
    'zoneRecords.typeRequired': 'Type is required',
    'zoneRecords.unknownType': 'Unknown type {type}',
    'zoneRecords.valueRequired': 'Value is required',
    'zoneRecords.aMustBeIpv4': 'A record must be an IPv4 address',
    'zoneRecords.aaaaMustBeIpv6': 'AAAA record must be an IPv6 address',
    'zoneRecords.macOnlyA': 'MAC is only valid on A and AAAA records',
    'zoneRecords.macInvalid': 'MAC must be 12 hex digits (aa:bb:cc:dd:ee:ff)',
    'zoneRecords.recordN': 'Record {n}: {message}',
  }
  let s = strings[key] ?? key
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      s = s.replaceAll(`{${k}}`, String(v))
    }
  }
  return s
}

onMounted(async () => {
  try {
    const [z, tpls, s] = await Promise.all([
      getDnsZone(route.params.id),
      listDnsTemplates(),
      listSOATemplates(),
    ])
    templates.value = tpls ?? []
    soas.value = s ?? []
    form.name = z.name
    form.type = z.type || 'forward'
    form.dns_template_id = z.dns_template_id
    form.records = (z.records || []).map(fromApiRecord)
    form.comment = z.comment || ''
    mark()
    loaded.value = true
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to load zone'), color: 'error' })
  }
})

function openImport() {
  importInput.value?.click()
}

function exportZoneFile() {
  const text = formatZoneFile({
    origin: form.name,
    soa: selectedSoa.value,
    defaultTtl: selectedTemplate.value?.default_ttl,
    nameservers: selectedNameservers.value,
    records: toApiRecords(form.records),
    comment: form.comment,
  })
  const blob = new Blob([text], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${form.name.replace(/[^\w.-]+/g, '_')}.zone`
  a.click()
  URL.revokeObjectURL(url)
}

function logImportProblem(message, attrs) {
  appendLog({
    level: 'ERROR',
    source: 'dns',
    message: `Zone import: ${message}`,
    attrs,
  })
}

function reportImportProblems(items) {
  if (!items.length) return
  const lines = items.map((item) => item.message)
  const extra = lines.length > 12 ? `; …and ${lines.length - 12} more` : ''
  toast.add({
    title:
      items.length === 1 ? items[0].message : `${items.length} unsupported types skipped on import`,
    description: items.length === 1 ? undefined : `${lines.slice(0, 12).join('; ')}${extra}`,
    color: 'error',
  })
  for (const item of items) {
    logImportProblem(item.message, {
      line: String(item.line),
      type: item.type,
      name: item.name || undefined,
    })
  }
}

async function onImportFile(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  try {
    const text = await file.text()
    const parsed = parseZoneFile(text, form.name)
    form.records = parsed.records
    const skipped = []
    if (parsed.skippedSoa) skipped.push('SOA')
    if (parsed.skippedApexNs) skipped.push('NS for @')
    toast.add({
      title: `Imported ${parsed.records.length} records`,
      description: skipped.length
        ? `${skipped.join(', ')} were skipped. Save to apply.`
        : 'Save to apply.',
      color: 'success',
    })
    reportImportProblems(parsed.unsupported || [])
  } catch (err) {
    const message = err.message || 'Could not import the file'
    toast.add({ title: message, color: 'error' })
    logImportProblem(message)
  }
}

async function save({ sync = false } = {}) {
  if (!canWrite.value || saving.value) return
  const validation = validateZoneRecords(form.records, recordT)
  if (validation) {
    toast.add({ title: validation, color: 'error' })
    return
  }
  saving.value = true
  try {
    const data = await updateDnsZone(route.params.id, {
      name: form.name,
      type: form.type,
      dns_template_id: form.dns_template_id,
      comment: form.comment,
      records: toApiRecords(form.records),
    })
    form.records = (data.records || []).map(fromApiRecord)
    form.dns_template_id = data.dns_template_id
    form.comment = data.comment || ''
    form.type = data.type || form.type
    mark()
    if (!sync) {
      toast.add({ title: 'Zone saved', color: 'success' })
      return
    }
    try {
      await triggerSync('dns')
      toast.add({ title: 'Zone saved and DNS sync queued', color: 'success' })
    } catch (err) {
      const alreadyRunning = err.response?.status === 409
      toast.add({
        title: alreadyRunning
          ? 'Zone saved; DNS sync already running'
          : 'Zone saved, but DNS sync failed',
        description: err.response?.data?.error ?? 'Failed to queue DNS sync.',
        color: alreadyRunning ? 'warning' : 'error',
      })
    }
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to save zone'), color: 'error' })
  } finally {
    saving.value = false
  }
}

function saveAndSync() {
  return save({ sync: true })
}

async function remove() {
  if (!canWrite.value || deleting.value) return
  if (!(await confirmDelete(`zone ${form.name}`))) return
  deleting.value = true
  try {
    await deleteDnsZone(route.params.id)
    mark()
    router.push('/dns')
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to delete zone'), color: 'error' })
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div v-if="loaded">
    <PageFormBar page>
      <template #title>
        <div class="flex min-w-0 items-center gap-2">
          <UButton to="/dns" color="neutral" variant="ghost" icon="i-lucide-arrow-left" />
          <span class="truncate">{{ form.name }}</span>
          <UBadge color="neutral" variant="subtle">{{ typeLabel }}</UBadge>
        </div>
      </template>
      <UButton v-if="canWrite" type="submit" form="dns-zone-form" :loading="saving">Save</UButton>
      <UButton v-if="canWrite" type="button" :loading="saving" @click="saveAndSync"
        >Save+sync</UButton
      >
    </PageFormBar>
    <UCard class="w-full min-w-0">
      <form id="dns-zone-form" @submit.prevent="save">
        <UTabs v-model="activeTab" :items="tabItems">
          <template #info>
            <div class="space-y-4 pt-4">
              <div v-if="canWrite">
                <UButton
                  type="button"
                  color="error"
                  variant="ghost"
                  icon="i-lucide-trash"
                  label="Delete"
                  :loading="deleting"
                  @click="remove"
                />
              </div>
              <div class="grid gap-x-4 gap-y-3 sm:grid-cols-2">
                <UFormField label="Name">
                  <UInput v-model="form.name" class="w-full" :disabled="!canWrite" />
                </UFormField>
                <UFormField
                  label="DNS template"
                  hint="NS, SOA, and in-zone nameserver addresses come from this template."
                  class="sm:col-span-2"
                >
                  <USelect
                    v-model="form.dns_template_id"
                    :items="templateItems"
                    class="w-full"
                    :disabled="!canWrite"
                  />
                </UFormField>
              </div>
              <UFormField label="Comments" description="Operator notes. Not part of the DNS RDATA.">
                <UTextarea
                  v-model="form.comment"
                  class="w-full font-mono"
                  :rows="8"
                  :disabled="!canWrite"
                  placeholder="Notes for this zone…"
                />
              </UFormField>
            </div>
          </template>
          <template #soa>
            <div class="space-y-4 pt-4">
              <p class="text-muted-color text-sm">Values come from the selected DNS template.</p>
              <template v-if="selectedSoa">
                <div class="grid grid-cols-2 gap-x-4 gap-y-3">
                  <UFormField label="Primary nameserver (MNAME)">
                    <UInput :model-value="selectedSoa.mname" disabled class="w-full" />
                  </UFormField>
                  <UFormField label="Email (RNAME)">
                    <UInput :model-value="selectedSoa.rname" disabled class="w-full" />
                  </UFormField>
                </div>
                <div class="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-5">
                  <UFormField label="Serial">
                    <UInput model-value="Calculated" disabled class="w-full" />
                  </UFormField>
                  <UFormField label="TTL">
                    <UInput :model-value="selectedSoa.ttl" disabled class="w-full" />
                  </UFormField>
                  <UFormField label="Refresh">
                    <UInput :model-value="selectedSoa.refresh" disabled class="w-full" />
                  </UFormField>
                  <UFormField label="Retry">
                    <UInput :model-value="selectedSoa.retry" disabled class="w-full" />
                  </UFormField>
                  <UFormField label="Expire">
                    <UInput :model-value="selectedSoa.expire" disabled class="w-full" />
                  </UFormField>
                </div>
                <div>
                  <div class="text-sm font-medium mb-1">Nameservers</div>
                  <ul v-if="selectedNameservers.length" class="text-sm font-mono">
                    <li v-for="(ns, i) in selectedNameservers" :key="i">
                      {{ ns.hostname }}<span v-if="ns.address"> {{ ns.address }}</span>
                    </li>
                  </ul>
                  <p v-else class="text-muted-color text-sm">—</p>
                </div>
              </template>
              <p v-else class="text-muted-color text-sm">
                Select a DNS template to see SOA values.
              </p>
            </div>
          </template>
          <template #records>
            <div class="pt-4">
              <div class="mb-3 inline-flex items-center gap-1 text-sm font-medium">
                Records
                <InfoPopover label="About zone records">
                  <ul>
                    <li>Leave TTL empty to use the template default.</li>
                    <li>
                      SOA, apex NS, and in-zone nameserver addresses come from the DNS template.
                    </li>
                    <li>SOA and apex NS are skipped on import.</li>
                  </ul>
                </InfoPopover>
              </div>
              <ZoneRecordsTable v-model="form.records" :disabled="!canWrite">
                <template #actions>
                  <UButton
                    type="button"
                    color="neutral"
                    variant="outline"
                    icon="i-lucide-download"
                    title="Download as a BIND zone file"
                    @click="exportZoneFile"
                  >
                    Export
                  </UButton>
                  <UButton
                    v-if="canWrite"
                    type="button"
                    color="neutral"
                    variant="outline"
                    icon="i-lucide-upload"
                    title="Replaces all records. SOA and NS for @ are ignored."
                    @click="openImport"
                  >
                    Import
                  </UButton>
                </template>
              </ZoneRecordsTable>
            </div>
          </template>
        </UTabs>
      </form>
    </UCard>
    <input
      ref="importInput"
      type="file"
      accept=".txt,.zone,text/plain"
      class="hidden"
      @change="onImportFile"
    />
  </div>
</template>
