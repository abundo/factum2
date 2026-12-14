<script setup>
import { computed, onMounted, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { ackIncident, getIncidents } from '@/api/monitoring'
import FormModal from '@/components/FormModal.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useAuthStore } from '@/stores/auth'
import { useSearch, valuesText } from '@/utils/search'

defineOptions({ name: 'IncidentsPage' })

const toast = useToast()
const authStore = useAuthStore()
const canWrite = computed(() => authStore.canWrite)

const items = ref([])
const loading = ref(true)
const error = ref(null)
const statusFilter = ref('open')
const ackOpen = ref(false)
const ackSaving = ref(false)
const ackForm = ref({ id: null, reason: '' })

const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.fingerprint, row.check_type, row.severity, row.status, row.site, row.message, row.acked_by),
)

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function load() {
  loading.value = true
  const params = {}
  if (statusFilter.value === 'active') {
    // client filter open+acked
  } else if (statusFilter.value) {
    params.status = statusFilter.value
  }
  getIncidents(params)
    .then((data) => {
      let rows = data.incidents ?? []
      if (statusFilter.value === 'active') {
        rows = rows.filter((r) => r.status === 'open' || r.status === 'acked')
      }
      items.value = rows
      error.value = null
    })
    .catch(() => {
      error.value = 'Failed to load incidents.'
    })
    .finally(() => {
      loading.value = false
    })
}

function openAck(row) {
  ackForm.value = { id: row.id, reason: '' }
  ackOpen.value = true
}

function saveAck() {
  const id = ackForm.value.id
  const reason = ackForm.value.reason?.trim() || ''
  if (!id) return
  ackSaving.value = true
  ackIncident(id, reason)
    .then(() => {
      ackOpen.value = false
      toast.add({ title: 'Acknowledged' })
      load()
    })
    .catch((err) => toast.add({ color: 'error', title: 'Ack failed', description: errMsg(err) }))
    .finally(() => {
      ackSaving.value = false
    })
}

onMounted(load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex items-center gap-2">
        <h4 class="m-0">Incidents</h4>
        <USelect
          v-model="statusFilter"
          :items="[
            { label: 'Open', value: 'open' },
            { label: 'Active (open+acked)', value: 'active' },
            { label: 'Acked', value: 'acked' },
            { label: 'Resolved', value: 'resolved' },
            { label: 'All', value: '' },
          ]"
          class="w-48"
          @update:model-value="load"
        />
      </div>
      <SearchInput v-model="search" />
    </div>
    <div class="mb-3">
      <InfoPopover label="About native incidents">
        <ul>
          <li>Lab alert lifecycle (M5). Soft/hard confirmation; one active incident per fingerprint.</li>
          <li>Silences and MaintenanceWindow affect notifications only, not raw check history.</li>
          <li>Native pages stay off by default; enable Native alerts / notifications in Settings.</li>
          <li>Dual-run: one notification owner per fingerprint (Icinga or native), never both.</li>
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
            <th class="py-2 pr-2 font-medium">Status</th>
            <th class="py-2 pr-2 font-medium">Severity</th>
            <th class="py-2 pr-2 font-medium">Check</th>
            <th class="py-2 pr-2 font-medium">Resource</th>
            <th class="py-2 pr-2 font-medium">Site</th>
            <th class="py-2 pr-2 font-medium">Owner</th>
            <th class="py-2 pr-2 font-medium">Message</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in filtered" :key="row.id" class="border-b border-default/60 align-top">
            <td class="py-2 pr-2">
              <UButton
                v-if="canWrite && (row.status === 'open' || row.status === 'acked')"
                icon="i-lucide-pencil"
                variant="outline"
                size="sm"
                aria-label="Acknowledge"
                @click="openAck(row)"
              />
            </td>
            <td class="py-2 pr-2">{{ row.status }}</td>
            <td class="py-2 pr-2">{{ row.severity }}</td>
            <td class="py-2 pr-2">{{ row.check_type }} #{{ row.check_id }}</td>
            <td class="py-2 pr-2">{{ row.resource_kind }}/{{ row.resource_id }} · {{ row.perspective_id }}</td>
            <td class="py-2 pr-2">{{ row.site || '—' }}</td>
            <td class="py-2 pr-2">{{ row.notification_owner }}</td>
            <td class="py-2 pr-2 max-w-md truncate" :title="row.message">{{ row.message }}</td>
          </tr>
          <tr v-if="!filtered.length">
            <td colspan="8" class="py-4 text-muted">
              {{ search && items.length ? 'Nothing matches the search.' : 'No incidents.' }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <FormModal v-model:open="ackOpen" :source="ackForm" title="Acknowledge incident">
    <template #body>
      <UFormField label="Reason" help="Stored on the incident and in the audit event.">
        <UTextarea v-model="ackForm.reason" class="w-full" :rows="3" autofocus />
      </UFormField>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" label="Cancel" variant="ghost" @click="close" />
        <UButton label="Acknowledge" :loading="ackSaving" @click="saveAck" />
      </div>
    </template>
  </FormModal>
</template>
