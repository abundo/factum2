<script setup>
import { computed, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { acceptPeeringChange, listPeeringChanges, rejectPeeringChange } from '@/api/peering'
import InfoPopover from '@/components/InfoPopover.vue'
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'

defineOptions({ name: 'PeeringChangesTab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

const toast = useToast()
const authStore = useAuthStore()
const items = ref([])
const loading = ref(true)
const error = ref(null)
const acting = ref(null)
const canWrite = computed(() => authStore.canWrite)

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'list_name', header: 'Prefix list' },
  { accessorKey: 'state', header: 'State' },
  { accessorKey: 'added', header: 'Added' },
  { accessorKey: 'removed', header: 'Removed' },
  { accessorKey: 'notify_status', header: 'Mail' },
  { id: 'devices', header: 'Devices' },
]

function load() {
  loading.value = true
  error.value = null
  listPeeringChanges()
    .then((data) => {
      items.value = (data ?? []).filter(
        (row) => row.state === 'pending' || row.state === 'accepted',
      )
    })
    .catch(() => {
      error.value = 'Failed to load changes.'
    })
    .finally(() => {
      loading.value = false
    })
}

function decide(row, accept) {
  acting.value = row.id
  const req = accept ? acceptPeeringChange(row.id) : rejectPeeringChange(row.id)
  req
    .then(() => load())
    .catch((err) => {
      toast.add({
        color: 'error',
        title: accept ? 'Accept failed' : 'Reject failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      acting.value = null
    })
}

useReloadWhenActive(() => props.active, load)
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center mb-4 shrink-0">
      <h4 class="m-0">Pending IRR changes</h4>
      <InfoPopover label="About IRR changes">
        <ul>
          <li>A fetch writes a pending change when the candidate set differs.</li>
          <li>Accept copies that set onto the prefix list.</li>
          <li>An empty candidate cannot be accepted.</li>
          <li>Nothing is pushed to a router from this tab.</li>
          <li>Mail shows skipped when there is nowhere to send the notice.</li>
          <li>After accept, Devices is how many routers have that change pushed.</li>
        </ul>
      </InfoPopover>
    </div>
    <UTable
      :data="items"
      :columns="columns"
      :loading="loading"
      :empty="error || 'No pending changes.'"
      class="min-h-0 flex-1"
    >
      <template #devices-cell="{ row }">
        <span v-if="row.original.state === 'pending'">—</span>
        <span v-else>{{ row.original.pushed }} of {{ row.original.devices }}</span>
      </template>
      <template #actions-cell="{ row }">
        <div v-if="canWrite && row.original.state === 'pending'" class="flex gap-1">
          <UButton
            label="Accept"
            size="sm"
            variant="outline"
            :loading="acting === row.original.id"
            @click="decide(row.original, true)"
          />
          <UButton
            label="Reject"
            size="sm"
            variant="ghost"
            :loading="acting === row.original.id"
            @click="decide(row.original, false)"
          />
        </div>
      </template>
    </UTable>
  </div>
</template>
