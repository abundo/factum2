<script setup>
import { computed, ref } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import {
  listPrefixLists,
  listRelationshipPolicies,
  listRouteMaps,
  putRelationshipPolicies,
} from '@/api/peering'
import InfoPopover from '@/components/InfoPopover.vue'
import PageFormBar from '@/components/PageFormBar.vue'
import { usePageForm } from '@/composables/useFormGuard'
import { useReloadWhenActive } from '@/composables/useReloadWhenActive'
import { useAuthStore } from '@/stores/auth'

defineOptions({ name: 'PeeringPolicyTab' })

const props = defineProps({
  active: { type: Boolean, default: false },
})

const toast = useToast()
const authStore = useAuthStore()
const relationships = [
  { value: 'customer', label: 'Customer' },
  { value: 'peer', label: 'Peer' },
  { value: 'transit', label: 'Transit' },
]
const directions = [
  { value: 'in', label: 'Inbound' },
  { value: 'out', label: 'Outbound' },
]

const lists = ref([])
const maps = ref([])
const cells = ref(blankCells())
const loading = ref(true)
const saving = ref(false)
const error = ref(null)
const canWrite = computed(() => authStore.canWrite)
const { mark, dirty } = usePageForm(cells)

const options = computed(() => [
  { label: 'None', value: 'none' },
  ...lists.value.map((list) => ({
    label: `${list.name} (${list.family} prefix list)`,
    value: `prefix_list:${list.id}`,
  })),
  ...maps.value.map((map) => ({
    label: `${map.name} (route map)`,
    value: `route_map:${map.id}`,
  })),
])

function blankCells() {
  const rows = []
  for (const relationship of relationships) {
    for (const direction of directions) {
      rows.push({
        relationship: relationship.value,
        direction: direction.value,
        object: 'none',
        acknowledge: false,
      })
    }
  }
  return rows
}

function labelFor(cell) {
  const relationship = relationships.find((item) => item.value === cell.relationship)
  const direction = directions.find((item) => item.value === cell.direction)
  return `${relationship.label} ${direction.label.toLowerCase()}`
}

function showAck(cell) {
  return (
    cell.relationship === 'transit' &&
    cell.direction === 'in' &&
    String(cell.object).startsWith('prefix_list:')
  )
}

function load() {
  loading.value = true
  error.value = null
  Promise.all([listPrefixLists(), listRouteMaps(), listRelationshipPolicies()])
    .then(([prefixLists, routeMaps, policies]) => {
      lists.value = prefixLists ?? []
      maps.value = routeMaps ?? []
      const next = blankCells()
      for (const policy of policies ?? []) {
        const cell = next.find(
          (item) =>
            item.relationship === policy.relationship && item.direction === policy.direction,
        )
        if (!cell) continue
        cell.object = `${policy.object_kind}:${policy.object_id}`
        if (
          policy.relationship === 'transit' &&
          policy.direction === 'in' &&
          policy.object_kind === 'prefix_list'
        ) {
          cell.acknowledge = true
        }
      }
      cells.value = next
      mark()
    })
    .catch(() => {
      error.value = 'Failed to load policies.'
    })
    .finally(() => {
      loading.value = false
    })
}

function save() {
  const policies = cells.value
    .filter((cell) => cell.object && cell.object !== 'none')
    .map((cell) => {
      const [objectKind, id] = cell.object.split(':')
      return {
        relationship: cell.relationship,
        direction: cell.direction,
        object_kind: objectKind,
        object_id: Number(id),
        acknowledge_transit_filter: showAck(cell) && cell.acknowledge,
      }
    })
  saving.value = true
  putRelationshipPolicies(policies)
    .then(() => {
      mark()
      toast.add({ color: 'success', title: 'Policies saved' })
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Save failed', description: err?.response?.data?.error })
    })
    .finally(() => {
      saving.value = false
    })
}

useReloadWhenActive(
  () => props.active,
  load,
  () => !dirty(),
)
</script>

<template>
  <div>
    <PageFormBar>
      <template #title>
        <span class="inline-flex items-center gap-2">
          Relationship policies
          <InfoPopover label="About relationship policies">
            <ul>
              <li>Each relationship and direction stores one prefix list or one route map.</li>
              <li>A cell left empty is cleared.</li>
              <li>
                Transit inbound is a route map that ends in permit all, unless you accept a prefix
                list.
              </li>
              <li>A saved transit prefix list does not ask again when its entries change.</li>
            </ul>
          </InfoPopover>
        </span>
      </template>
      <UButton
        v-if="canWrite"
        label="Save"
        icon="i-lucide-check"
        :loading="saving"
        :disabled="loading"
        @click="save"
      />
    </PageFormBar>

    <p v-if="error" class="text-sm text-error">{{ error }}</p>
    <div v-else class="flex max-w-3xl flex-col gap-4">
      <div
        v-for="cell in cells"
        :key="cell.relationship + cell.direction"
        class="flex flex-col gap-2"
      >
        <div class="text-sm font-medium">{{ labelFor(cell) }}</div>
        <USelect
          v-model="cell.object"
          :items="options"
          :disabled="!canWrite || loading"
          class="w-full"
        />
        <UCheckbox
          v-if="showAck(cell)"
          v-model="cell.acknowledge"
          :disabled="!canWrite"
          label="Use this prefix list for transit inbound"
        />
      </div>
    </div>
  </div>
</template>
