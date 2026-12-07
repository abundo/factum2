<script setup>
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PeeringCandidatesTab from './PeeringCandidatesTab.vue'
import PeeringChangesTab from './PeeringChangesTab.vue'
import PeeringIXTab from './PeeringIXTab.vue'
import PeeringPNITab from './PeeringPNITab.vue'
import PeeringPolicyTab from './PeeringPolicyTab.vue'
import PeeringPrefixListTab from './PeeringPrefixListTab.vue'
import PeeringRouteMapTab from './PeeringRouteMapTab.vue'
import PeeringSessionsTab from './PeeringSessionsTab.vue'

defineOptions({ name: 'PeeringPage' })

const route = useRoute()
const router = useRouter()

const tabs = [
  { label: 'Sessions', value: 'sessions', slot: 'sessions', icon: 'i-lucide-share-2' },
  { label: 'Internet exchanges', value: 'ix', slot: 'ix', icon: 'i-lucide-landmark' },
  { label: 'PNIs', value: 'pnis', slot: 'pnis', icon: 'i-lucide-cable' },
  { label: 'Prefix lists', value: 'lists', slot: 'lists', icon: 'i-lucide-list' },
  { label: 'Route maps', value: 'maps', slot: 'maps', icon: 'i-lucide-signpost' },
  { label: 'Policies', value: 'policies', slot: 'policies', icon: 'i-lucide-waypoints' },
  { label: 'Changes', value: 'changes', slot: 'changes', icon: 'i-lucide-git-compare' },
  { label: 'Candidates', value: 'candidates', slot: 'candidates', icon: 'i-lucide-radar' },
]

const tab = computed({
  get: () => (tabs.some((item) => item.value === route.query.tab) ? route.query.tab : 'sessions'),
  set: (value) =>
    router.replace({ query: { ...route.query, tab: value === 'sessions' ? undefined : value } }),
})
</script>

<template>
  <UTabs v-model="tab" :items="tabs" :unmount-on-hide="false">
    <template #sessions>
      <div class="pt-2">
        <PeeringSessionsTab :active="tab === 'sessions'" />
      </div>
    </template>
    <template #ix>
      <div class="pt-2">
        <PeeringIXTab :active="tab === 'ix'" />
      </div>
    </template>
    <template #pnis>
      <div class="pt-2">
        <PeeringPNITab :active="tab === 'pnis'" />
      </div>
    </template>
    <template #lists>
      <div class="pt-2">
        <PeeringPrefixListTab :active="tab === 'lists'" />
      </div>
    </template>
    <template #maps>
      <div class="pt-2">
        <PeeringRouteMapTab :active="tab === 'maps'" />
      </div>
    </template>
    <template #policies>
      <div class="pt-2">
        <PeeringPolicyTab :active="tab === 'policies'" />
      </div>
    </template>
    <template #changes>
      <div class="pt-2">
        <PeeringChangesTab :active="tab === 'changes'" />
      </div>
    </template>
    <template #candidates>
      <div class="pt-2">
        <PeeringCandidatesTab :active="tab === 'candidates'" />
      </div>
    </template>
  </UTabs>
</template>
