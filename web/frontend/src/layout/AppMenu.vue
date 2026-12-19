<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { openCaptureWindow } from '@/composables/useCaptureWindow'
import { useAuthStore } from '@/stores/auth'

const authStore = useAuthStore()
const route = useRoute()

// Shared across the per-group AccordionRoots inside UNavigationMenu. Selecting a
// leaf item (or changing route) keeps only the matching heading(s) open.
//
// Nested accordions (Admin → Settings/Sources/Destinations/Services) forward
// the same update:modelValue. Their model is only their own items, so closing
// the last one emits [] and would wipe every top-level heading. OPEN_ANCHOR
// stays in this list so a real top-level emit always includes it; nested
// emits do not, and are ignored.
const OPEN_ANCHOR = '__menu__'
const openSections = ref([OPEN_ANCHOR])

function section(label, children) {
  return [
    {
      label,
      value: label.toLowerCase(),
      children,
    },
  ]
}

// DNS and Certificates sit under Services. The heading is omitted when both features are off.
// DNS zones, templates, SOA templates, and DNSSEC policies are tabs on /dns.
// Certificates, accounts, and challenges are tabs on /certs.
// Services, Jobs, and Provisioning → Config / Maintenance are beta: admins only.
function servicesSection(authStore) {
  if (!authStore.isAdmin) return []
  const children = []
  if (authStore.dnsZonesEnabled) {
    children.push({ label: 'DNS', icon: 'i-lucide-globe-2', to: '/dns' })
  }
  if (authStore.certsEnabled) {
    children.push({ label: 'Certificates', icon: 'i-lucide-file-key', to: '/certs' })
  }
  if (!children.length) return []
  // section() is already one menu group. Wrap it so the spread in groups
  // pushes that group, matching the other optional headings.
  return [section('Services', children)]
}

function pathMatches(to, exact, path) {
  if (!to) return false
  if (exact) return path === to
  return path === to || path.startsWith(`${to}/`)
}

function containsPath(item, path) {
  if (pathMatches(item.to, item.exact, path)) return true
  return item.children?.some((child) => containsPath(child, path)) ?? false
}

function openValuesForPath(path) {
  const values = []
  for (const group of groups.value) {
    for (const item of group) {
      if (item.value && containsPath(item, path)) {
        values.push(item.value)
      }
    }
  }
  return values
}

function collapseToPath(path) {
  openSections.value = [OPEN_ANCHOR, ...openValuesForPath(path)]
}

function topLevelValues() {
  const values = new Set()
  for (const group of groups.value) {
    for (const item of group) {
      if (item.value) values.add(item.value)
    }
  }
  return values
}

function onOpenSectionsUpdate(val) {
  const incoming = Array.isArray(val) ? val : val != null ? [val] : []
  if (!incoming.includes(OPEN_ANCHOR)) return
  const allowed = topLevelValues()
  openSections.value = [OPEN_ANCHOR, ...incoming.filter((v) => allowed.has(v))]
}

function decorate(item, path) {
  const next = { ...item }
  if (next.children?.length) {
    next.children = next.children.map((child) => decorate(child, path))
    next.open = containsPath(next, path)
  } else if (next.to) {
    next.onSelect = () => collapseToPath(next.to)
  }
  return next
}

const groups = computed(() => {
  const result = [[{ label: 'Home', icon: 'i-lucide-home', to: '/', exact: true }]]

  // A user with no role (not admin/operator/viewer) only gets Home
  // and their own profile - see web/auth.go's RequireRead/RequireWrite,
  // which reject every other API route for them.
  if (authStore.canRead) {
    result.push(
      ...(authStore.organizationEnabled
        ? [
            section('Organization', [
              { label: 'Customers', icon: 'i-lucide-building-2', to: '/tenant/customer' },
              { label: 'Contacts', icon: 'i-lucide-book-user', to: '/tenant/contact' },
              { label: 'Sites', icon: 'i-lucide-map-pin', to: '/tenant/site' },
            ]),
          ]
        : []),
      section('Provisioning', [
        { label: 'Services', icon: 'i-lucide-zap', to: '/service' },
        ...(authStore.isAdmin
          ? [
              { label: 'Config', icon: 'i-lucide-settings-2', to: '/config' },
              { label: 'Peering', icon: 'i-lucide-waypoints', to: '/peering' },
            ]
          : []),
        ...(authStore.isAdmin && authStore.opticalEnabled
          ? [{ label: 'Maintenance', icon: 'i-lucide-wrench', to: '/maintenance' }]
          : []),
      ]),
      section('Infrastructure', [
        { label: 'Network map', icon: 'i-lucide-globe', to: '/network-map' },
        { label: 'Weathermaps', icon: 'i-lucide-waypoints', to: '/maps' },
        ...(authStore.nativeAlertsEnabled
          ? [{ label: 'Incidents', icon: 'i-lucide-bell', to: '/monitoring/incidents' }]
          : []),
        ...(authStore.nativeDashboardsEnabled
          ? [
              { label: 'Dashboards', icon: 'i-lucide-layout-dashboard', to: '/monitoring/dashboards' },
            ]
          : []),
        { label: 'Racks', icon: 'i-lucide-rows-3', to: '/dcim/racks' },
        { label: 'Floor plans', icon: 'i-lucide-layout-panel-left', to: '/dcim/floor-plans' },
        { label: 'Connections', icon: 'i-lucide-share-2', to: '/dcim/connections' },
      ]),
      section('DCIM', [
        { label: 'Devices', icon: 'i-lucide-server', to: '/device' },
        { label: 'Interfaces', icon: 'i-lucide-cable', to: '/dcim/interfaces' },
        { label: 'Interface types', icon: 'i-lucide-tag', to: '/dcim/interface-types' },
        { label: 'Alarm timeperiods', icon: 'i-lucide-clock', to: '/dcim/alarm-timeperiods' },
        { label: 'Manufacturers', icon: 'i-lucide-factory', to: '/dcim/manufacturers' },
        { label: 'Device types', icon: 'i-lucide-cpu', to: '/dcim/device-types' },
        { label: 'Platforms', icon: 'i-lucide-layers', to: '/dcim/platforms' },
        { label: 'Device roles', icon: 'i-lucide-badge', to: '/dcim/device-roles' },
        ...(authStore.oxidizedEnabled
          ? [{ label: 'Oxidized', icon: 'i-lucide-save', to: '/oxidized' }]
          : []),
      ]),
      ...(authStore.ipamEnabled
        ? [
            section('IPAM', [
              { label: 'Prefixes', icon: 'i-lucide-binary', to: '/ipam', exact: true },
              { label: 'IP addresses', icon: 'i-lucide-network', to: '/ipam/addresses' },
              { label: 'IP ranges', icon: 'i-lucide-rows-2', to: '/ipam/ranges' },
              { label: 'ASNs', icon: 'i-lucide-hash', to: '/ipam/asns' },
              { label: 'Route targets', icon: 'i-lucide-route', to: '/ipam/route-targets' },
            ]),
          ]
        : []),
      ...servicesSection(authStore),
      ...(authStore.isAdmin
        ? [
            section('Jobs', [
              { label: 'Overview', icon: 'i-lucide-refresh-cw', to: '/sync/overview' },
              { label: 'Scheduler', icon: 'i-lucide-clock', to: '/sync/schedules' },
              {
                label: 'Device deletions',
                icon: 'i-lucide-trash-2',
                to: '/sync/librenms-deletions',
              },
            ]),
          ]
        : []),
      section('Tools', [
        { label: 'Device config', icon: 'i-lucide-square-terminal', to: '/tools/configuration' },
        {
          label: 'Packet capture',
          icon: 'i-lucide-radar',
          to: '/capture',
          slot: 'capture',
          // Sit the new-window control next to the label, not at the row edge.
          ui: { linkTrailing: '!ms-0' },
        },
        ...(authStore.storageEnabled
          ? [{ label: 'Software', icon: 'i-lucide-package', to: '/software' }]
          : []),
      ]),
    )
  }

  result.push(section('Help', [{ label: 'Documentation', icon: 'i-lucide-book-open', to: '/doc' }]))

  if (authStore.isAdmin) {
    result.push(
      section('Admin', [
        { label: 'Directory', icon: 'i-lucide-folder-tree', to: '/admin/directory' },
        {
          label: 'Settings',
          icon: 'i-lucide-settings',
          children: [
            {
              label: 'Factum',
              icon: 'i-lucide-sliders-horizontal',
              to: '/admin/settings/factum',
            },
            ...(authStore.opticalEnabled
              ? [{ label: 'Optical', icon: 'i-lucide-aperture', to: '/admin/settings/optical' }]
              : []),
            {
              label: 'Dashboard',
              icon: 'i-lucide-layout-dashboard',
              to: '/admin/settings/dashboard',
            },
            { label: 'Peering', icon: 'i-lucide-share-2', to: '/admin/settings/peering' },
            { label: 'Worker nodes', icon: 'i-lucide-server-cog', to: '/admin/worker-nodes' },
            { label: 'Device sync', icon: 'i-lucide-key-round', to: '/admin/device-sync' },
          ],
        },
        {
          label: 'Sources',
          icon: 'i-lucide-database',
          children: [
            { label: 'BECS', icon: 'i-lucide-radio-tower', to: '/admin/sources/becs' },
            { label: 'Netbox', icon: 'i-lucide-boxes', to: '/admin/sources/netbox' },
            { label: 'Lime', icon: 'i-lucide-contact', to: '/admin/sources/lime' },
          ],
        },
        {
          label: 'Destinations',
          icon: 'i-lucide-send',
          children: [
            {
              label: 'Certificates',
              icon: 'i-lucide-file-key',
              to: '/admin/destinations/certificates',
            },
            {
              label: 'Common',
              icon: 'i-lucide-list-filter',
              to: '/admin/destinations/common',
            },
            { label: 'DHCP', icon: 'i-lucide-router', to: '/admin/destinations/dhcp' },
            { label: 'DNS', icon: 'i-lucide-globe-2', to: '/admin/destinations/dns' },
            { label: 'Icinga', icon: 'i-lucide-bell', to: '/admin/destinations/icinga' },
            { label: 'LibreNMS', icon: 'i-lucide-activity', to: '/admin/destinations/librenms' },
            { label: 'Oxidized', icon: 'i-lucide-save', to: '/admin/destinations/oxidized' },
            {
              label: 'Prometheus',
              icon: 'i-lucide-chart-line',
              to: '/admin/destinations/prometheus',
            },
          ],
        },
        {
          label: 'Services',
          icon: 'i-lucide-radio',
          children: [{ label: 'RADIUS', icon: 'i-lucide-shield-check', to: '/admin/radius' }],
        },
      ]),
    )
  }

  return result
})

const items = computed(() =>
  groups.value.map((group) => group.map((item) => decorate(item, route.path))),
)

watch(
  () => route.path,
  (path) => collapseToPath(path),
  { immediate: true },
)
</script>

<template>
  <UNavigationMenu
    :model-value="openSections"
    orientation="vertical"
    :items="items"
    class="w-full"
    @update:model-value="onOpenSectionsUpdate"
  >
    <template #capture-trailing>
      <span
        role="button"
        tabindex="0"
        class="inline-flex items-center justify-center rounded-md p-0.5 text-muted hover:bg-elevated hover:text-highlighted"
        aria-label="Open packet capture in a new window"
        title="Open in a new window"
        @click.stop.prevent="openCaptureWindow()"
        @keydown.enter.stop.prevent="openCaptureWindow()"
        @keydown.space.stop.prevent="openCaptureWindow()"
      >
        <UIcon name="i-lucide-plus" class="size-4" />
      </span>
    </template>
  </UNavigationMenu>
</template>
