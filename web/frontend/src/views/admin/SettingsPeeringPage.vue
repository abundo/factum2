<script setup>
import { useToast } from '@nuxt/ui/composables'
import { onMounted, ref } from 'vue'
import { listFetchSources, saveFetchSources } from '@/api/peering'
import { getPeeringSettings, savePeeringSettings } from '@/api/settings'
import PageFormBar from '@/components/PageFormBar.vue'
import PasswordInput from '@/components/PasswordInput.vue'
import { usePageForm } from '@/composables/useFormGuard'

defineOptions({ name: 'SettingsPeeringPage' })

const toast = useToast()
const form = ref({ apiKey: '', notify: '', clearKey: false, sources: [] })
const sourceLabel = {
  ripe: 'RIPE',
  radb: 'RADB',
  apnic: 'APNIC',
  arin: 'ARIN',
  afrinic: 'AFRINIC',
  lacnic: 'LACNIC',
}
const { mark } = usePageForm(form)
const keySet = ref(false)
const loading = ref(true)
const saving = ref(false)
const forbidden = ref(false)
const loadError = ref(false)

function apply(data, sources) {
  keySet.value = !!data?.peeringdb_api_key_set
  form.value = {
    apiKey: '',
    notify: data?.peering_notify_to || '',
    clearKey: false,
    sources: (sources || []).map((row) => ({
      kind: row.kind,
      enabled: !!row.enabled,
      position: row.position,
    })),
  }
  mark()
}

function load() {
  loading.value = true
  forbidden.value = false
  loadError.value = false
  Promise.all([getPeeringSettings(), listFetchSources()])
    .then(([data, sources]) => apply(data, sources))
    .catch((err) => {
      const status = err.response?.status
      if (status === 401 || status === 403) forbidden.value = true
      else loadError.value = true
    })
    .finally(() => {
      loading.value = false
    })
}

function save() {
  const payload = { peering_notify_to: form.value.notify }
  if (form.value.clearKey) payload.peeringdb_api_key_clear = true
  else if (form.value.apiKey.trim()) payload.peeringdb_api_key = form.value.apiKey.trim()
  const sources = form.value.sources.map((row) => ({ kind: row.kind, enabled: !!row.enabled }))
  saving.value = true
  savePeeringSettings(payload)
    .then((data) => saveFetchSources(sources).then((rows) => apply(data, rows)))
    .then(() => {
      toast.add({ color: 'success', title: 'Saved' })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Save failed',
        description: err.response?.data?.error,
      })
    })
    .finally(() => {
      saving.value = false
    })
}

onMounted(load)
</script>

<template>
  <div v-if="forbidden" class="card">
    <UAlert
      color="error"
      variant="subtle"
      title="You need administrator permissions to view settings."
    />
  </div>
  <div v-else-if="loadError" class="card">
    <UAlert color="error" variant="subtle" title="Failed to load peering settings." />
  </div>
  <div v-else class="card">
    <PageFormBar page title="Peering">
      <UButton
        label="Save"
        icon="i-lucide-check"
        :loading="saving"
        :disabled="loading"
        @click="save"
      />
    </PageFormBar>
    <div v-if="loading" class="flex justify-center p-4">
      <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
    </div>
    <div v-else class="flex max-w-xl flex-col gap-6 py-4">
      <UFormField
        label="PeeringDB API key"
        help="Sent only to www.peeringdb.com. Leave this blank to keep the stored key."
      >
        <PasswordInput
          id="peeringdb_api_key"
          v-model="form.apiKey"
          :placeholder="keySet ? 'Key is set' : 'No key'"
        />
      </UFormField>
      <UCheckbox v-model="form.clearKey" label="Clear the stored key" />
      <UFormField
        label="IRR notify"
        help="One address per line, or comma-separated. Fetch mail uses this list."
      >
        <UTextarea id="peering_notify_to" v-model="form.notify" class="w-full" :rows="4" />
      </UFormField>
      <div class="flex flex-col gap-2">
        <div class="flex items-center gap-1">
          <p class="m-0 text-sm font-medium">IRR registries</p>
          <InfoPopover label="About IRR registries">
            <ul>
              <li>A prefix-list fetch queries the enabled registries, in this order.</li>
              <li>The address of each registry is fixed.</li>
            </ul>
          </InfoPopover>
        </div>
        <UCheckbox
          v-for="row in form.sources"
          :key="row.kind"
          v-model="row.enabled"
          :label="sourceLabel[row.kind] || row.kind"
        />
      </div>
    </div>
  </div>
</template>
