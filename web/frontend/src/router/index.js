import { createRouter, createWebHistory } from 'vue-router'
import AppLayout from '@/layout/AppLayout.vue'
import { confirmDiscard } from '@/composables/useFormGuard'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/auth/LoginPage.vue'),
    },
    {
      path: '/capture/window',
      name: 'capture-window',
      meta: { title: 'Packet capture', requiresRead: true },
      component: () => import('@/views/capture/CaptureWindowPage.vue'),
    },
    {
      path: '/forgot-password',
      name: 'forgot-password',
      component: () => import('@/views/auth/ForgotPasswordPage.vue'),
    },
    {
      path: '/reset-password',
      name: 'reset-password',
      component: () => import('@/views/auth/ResetPasswordPage.vue'),
    },
    {
      path: '/',
      component: AppLayout,
      children: [
        {
          path: '/',
          name: 'dashboard',
          component: () => import('@/views/DashboardPage.vue'),
        },
        {
          path: '/about',
          name: 'about',
          meta: { title: 'About' },
          component: () => import('@/views/AboutPage.vue'),
        },
        {
          path: '/tenant/customer',
          name: 'customers',
          meta: { requiresRead: true, requiresOrganization: true },
          component: () => import('@/views/customer/CustomerList.vue'),
        },
        {
          path: '/tenant/contact',
          name: 'contacts',
          meta: { title: 'Contacts', requiresRead: true, requiresOrganization: true },
          component: () => import('@/views/contact/ContactList.vue'),
        },
        {
          path: '/tenant/site',
          name: 'sites',
          meta: { title: 'Sites', requiresRead: true, requiresOrganization: true },
          component: () => import('@/views/site/SitePage.vue'),
        },
        {
          path: '/maintenance',
          name: 'maintenance',
          meta: { requiresAdmin: true },
          component: () => import('@/views/maintenance/MaintenanceList.vue'),
        },
        {
          path: '/service',
          name: 'service',
          meta: { requiresRead: true },
          component: () => import('@/views/service/ServiceList.vue'),
        },
        {
          path: '/service/new',
          name: 'service-new',
          meta: { requiresWrite: true },
          component: () => import('@/views/service/ServiceCreateWizard.vue'),
        },
        {
          path: '/config',
          name: 'config',
          meta: { title: 'Config', requiresAdmin: true },
          component: () => import('@/views/config/ConfigPage.vue'),
        },
        {
          path: '/peering',
          name: 'peering',
          meta: { title: 'Peering', requiresAdmin: true },
          component: () => import('@/views/peering/PeeringPage.vue'),
        },
        {
          path: '/device',
          name: 'devices',
          meta: { requiresRead: true },
          component: () => import('@/views/device/DeviceList.vue'),
        },
        {
          path: '/dcim/interfaces',
          name: 'dcim-interfaces',
          meta: { title: 'Interfaces', requiresRead: true },
          component: () => import('@/views/dcim/InterfaceList.vue'),
        },
        {
          path: '/dcim/interface-types',
          name: 'dcim-interface-types',
          meta: { title: 'Interface types', requiresRead: true },
          component: () => import('@/views/dcim/InterfaceTypeList.vue'),
        },
        {
          path: '/dcim/alarm-timeperiods',
          name: 'dcim-alarm-timeperiods',
          meta: { title: 'Alarm timeperiods', requiresRead: true },
          component: () => import('@/views/dcim/AlarmTimeperiodList.vue'),
        },
        {
          path: '/dcim/manufacturers',
          name: 'dcim-manufacturers',
          meta: { title: 'Manufacturers', requiresRead: true },
          component: () => import('@/views/dcim/ManufacturerList.vue'),
        },
        {
          path: '/dcim/device-types',
          name: 'dcim-device-types',
          meta: { title: 'Device types', requiresRead: true },
          component: () => import('@/views/dcim/DeviceTypeList.vue'),
        },
        {
          path: '/dcim/platforms',
          name: 'dcim-platforms',
          meta: { title: 'Platforms', requiresRead: true },
          component: () => import('@/views/dcim/PlatformList.vue'),
        },
        {
          path: '/dcim/device-roles',
          name: 'dcim-device-roles',
          meta: { title: 'Device roles', requiresRead: true },
          component: () => import('@/views/dcim/DeviceRoleList.vue'),
        },
        {
          path: '/dcim/racks',
          name: 'dcim-racks',
          meta: { title: 'Racks', requiresRead: true },
          component: () => import('@/views/dcim/RackListPage.vue'),
        },
        {
          path: '/dcim/racks/:id',
          name: 'dcim-rack',
          meta: { title: 'Rack', requiresRead: true },
          component: () => import('@/views/dcim/RackPage.vue'),
        },
        {
          path: '/dcim/floor-plans',
          name: 'dcim-floor-plans',
          meta: { title: 'Floor plans', requiresRead: true },
          component: () => import('@/views/dcim/FloorPlanListPage.vue'),
        },
        {
          path: '/dcim/floor-plans/:id',
          name: 'dcim-floor-plan',
          meta: { title: 'Floor plan', requiresRead: true },
          component: () => import('@/views/dcim/FloorPlanPage.vue'),
        },
        {
          path: '/dcim/connections',
          name: 'dcim-connections',
          meta: { title: 'Connections', requiresRead: true },
          component: () => import('@/views/dcim/ConnectionsPage.vue'),
        },
        {
          path: '/maps',
          name: 'maps',
          meta: { title: 'Weathermaps', requiresRead: true },
          component: () => import('@/views/maps/MapsListPage.vue'),
        },
        {
          path: '/maps/:id',
          name: 'map-editor',
          meta: { title: 'Weathermap', requiresRead: true },
          component: () => import('@/views/maps/MapEditorPage.vue'),
        },
        {
          path: '/monitoring/incidents',
          name: 'monitoring-incidents',
          meta: { title: 'Incidents', requiresRead: true, requiresNativeAlerts: true },
          component: () => import('@/views/monitoring/IncidentsPage.vue'),
        },
        {
          path: '/monitoring/dashboards',
          name: 'monitoring-dashboards',
          meta: { title: 'Dashboards', requiresRead: true, requiresNativeDashboards: true },
          component: () => import('@/views/monitoring/DashboardsListPage.vue'),
        },
        {
          path: '/monitoring/dashboards/:id',
          name: 'monitoring-dashboard',
          meta: { title: 'Dashboard', requiresRead: true, requiresNativeDashboards: true },
          component: () => import('@/views/monitoring/DashboardViewPage.vue'),
        },
        {
          path: '/monitoring/resources/:kind/:id',
          name: 'monitoring-resource',
          meta: { title: 'Resource', requiresRead: true, requiresNativeDashboards: true },
          component: () => import('@/views/monitoring/ResourceDashboardPage.vue'),
        },
        {
          path: '/oxidized',
          name: 'oxidized',
          meta: { title: 'Oxidized', requiresRead: true, requiresOxidized: true },
          component: () => import('@/views/oxidized/OxidizedBrowserPage.vue'),
        },
        {
          path: '/software',
          name: 'software',
          meta: { title: 'Software', requiresRead: true, requiresStorage: true },
          component: () => import('@/views/software/SoftwarePage.vue'),
        },
        {
          path: '/ipam',
          name: 'ipam',
          meta: { requiresRead: true, requiresIpam: true },
          component: () => import('@/views/ipam/IpamPage.vue'),
        },
        {
          path: '/ipam/addresses',
          name: 'ipam-addresses',
          meta: { title: 'IP addresses', requiresRead: true, requiresIpam: true },
          component: () => import('@/views/ipam/IpamAddressList.vue'),
        },
        {
          path: '/ipam/ranges',
          name: 'ipam-ranges',
          meta: { title: 'IP ranges', requiresRead: true, requiresIpam: true },
          component: () => import('@/views/ipam/IpamRangeList.vue'),
        },
        {
          path: '/ipam/asns',
          name: 'ipam-asns',
          meta: { title: 'ASNs', requiresRead: true, requiresIpam: true },
          component: () => import('@/views/ipam/IpamASNPage.vue'),
        },
        {
          path: '/ipam/route-targets',
          name: 'ipam-route-targets',
          meta: { title: 'Route targets', requiresRead: true, requiresIpam: true },
          component: () => import('@/views/ipam/IpamRouteTargetList.vue'),
        },
        {
          path: '/dns',
          name: 'dns',
          meta: { title: 'DNS', requiresAdmin: true, requiresDnsZones: true },
          component: () => import('@/views/dns/DnsPage.vue'),
        },
        {
          path: '/dns/zones',
          redirect: '/dns',
        },
        {
          path: '/dns/zones/:id',
          name: 'dns-zone',
          meta: { title: 'Zone', requiresAdmin: true, requiresDnsZones: true },
          component: () => import('@/views/dns/DnsZoneDetailPage.vue'),
        },
        {
          path: '/dns/templates',
          redirect: '/dns?tab=templates',
        },
        {
          path: '/dns/soa-templates',
          redirect: '/dns?tab=soa',
        },
        {
          path: '/dns/dnssec-policies',
          redirect: '/dns?tab=dnssec',
        },
        {
          path: '/certs',
          name: 'certs',
          meta: { title: 'Certificates', requiresAdmin: true, requiresCerts: true },
          component: () => import('@/views/certs/CertsPage.vue'),
        },
        {
          path: '/certs/accounts',
          redirect: '/certs?tab=accounts',
        },
        {
          path: '/certs/challenges',
          redirect: '/certs?tab=challenges',
        },
        {
          path: '/ipam/:id',
          redirect: '/ipam',
        },
        {
          path: '/network-map',
          name: 'network-map',
          meta: { title: 'Network map', requiresRead: true },
          component: () => import('@/views/topology/NetworkMap.vue'),
        },
        {
          path: '/tools/configuration',
          name: 'tools-configuration',
          meta: { title: 'Device config', requiresRead: true },
          component: () => import('@/views/dcim/RunningConfigPage.vue'),
        },
        {
          path: '/sync/overview',
          name: 'sync-overview',
          meta: { title: 'Overview', requiresAdmin: true },
          component: () => import('@/views/sync/JobsPage.vue'),
        },
        {
          // Worker-node table from the old Job status page.
          path: '/sync/status',
          redirect: '/sync/overview?tab=workers',
        },
        {
          path: '/sync/schedules',
          name: 'sync-schedules',
          meta: { title: 'Scheduler', requiresAdmin: true },
          component: () => import('@/views/sync/JobSchedulerPage.vue'),
        },
        {
          path: '/sync/librenms-deletions',
          name: 'sync-librenms-deletions',
          meta: { title: 'Device deletions', requiresAdmin: true },
          component: () => import('@/views/sync/LibrenmsPendingDeletesPage.vue'),
        },
        {
          path: '/capture',
          name: 'capture',
          meta: { title: 'Packet capture', requiresRead: true },
          component: () => import('@/views/capture/CapturePage.vue'),
        },
        {
          path: '/report',
          name: 'reports',
          meta: { title: 'Reports' },
          component: () => import('@/views/PlaceholderPage.vue'),
        },
        {
          path: '/user-settings',
          name: 'user-settings',
          component: () => import('@/views/UserSettingsPage.vue'),
        },
        {
          path: '/user-settings/password',
          name: 'user-settings-password',
          component: () => import('@/views/ChangePasswordPage.vue'),
        },
        {
          path: '/admin/directory',
          name: 'admin-directory',
          meta: { title: 'Directory', requiresAdmin: true },
          component: () => import('@/views/admin/DirectoryPage.vue'),
        },
        {
          path: '/admin/users',
          redirect: '/admin/directory',
        },
        {
          path: '/admin/roles',
          redirect: '/admin/directory',
        },
        {
          path: '/admin/worker-nodes',
          name: 'admin-worker-nodes',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/WorkerNodeList.vue'),
        },
        {
          path: '/admin/device-sync',
          name: 'admin-device-sync',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/DeviceSyncPage.vue'),
        },
        {
          path: '/admin/settings/sources',
          redirect: '/admin/sources/becs',
        },
        {
          path: '/admin/settings/destinations',
          redirect: '/admin/destinations/certificates',
        },
        {
          path: '/admin/sources',
          redirect: '/admin/sources/becs',
        },
        {
          path: '/admin/sources/becs',
          name: 'admin-sources-becs',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsBecsPage.vue'),
        },
        {
          path: '/admin/sources/netbox',
          name: 'admin-sources-netbox',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsNetboxPage.vue'),
        },
        {
          path: '/admin/sources/lime',
          name: 'admin-sources-lime',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsLimePage.vue'),
        },
        {
          path: '/admin/destinations',
          redirect: '/admin/destinations/certificates',
        },
        {
          path: '/admin/destinations/certificates',
          name: 'admin-destinations-certificates',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsCertsPage.vue'),
        },
        {
          path: '/admin/destinations/common',
          name: 'admin-destinations-common',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsCommonPage.vue'),
        },
        {
          path: '/admin/destinations/dhcp',
          name: 'admin-destinations-dhcp',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsDhcpPage.vue'),
        },
        {
          path: '/admin/destinations/dns',
          name: 'admin-destinations-dns',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsDnsPage.vue'),
        },
        {
          path: '/admin/destinations/icinga',
          name: 'admin-destinations-icinga',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsIcingaPage.vue'),
        },
        {
          path: '/admin/destinations/librenms',
          name: 'admin-destinations-librenms',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsLibrenmsPage.vue'),
        },
        {
          path: '/admin/destinations/oxidized',
          name: 'admin-destinations-oxidized',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsOxidizedPage.vue'),
        },
        {
          path: '/admin/destinations/prometheus',
          name: 'admin-destinations-prometheus',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsPrometheusPage.vue'),
        },
        {
          path: '/admin/settings/factum',
          name: 'admin-settings-factum',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsFactumPage.vue'),
        },
        {
          path: '/admin/settings/optical',
          name: 'admin-settings-optical',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsOpticalPage.vue'),
        },
        {
          path: '/admin/settings/dashboard',
          name: 'admin-settings-dashboard',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsDashboardPage.vue'),
        },
        {
          path: '/admin/settings/peering',
          name: 'admin-settings-peering',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/SettingsPeeringPage.vue'),
        },
        {
          path: '/admin/authentication',
          redirect: '/admin/directory',
        },
        {
          path: '/admin/authorization',
          redirect: { path: '/admin/directory', query: { tab: 'authorization' } },
        },
        {
          path: '/admin/radius',
          name: 'admin-radius',
          meta: { requiresAdmin: true },
          component: () => import('@/views/admin/RadiusPage.vue'),
        },
        {
          path: '/doc/:slug?',
          name: 'documentation',
          meta: { title: 'Documentation' },
          component: () => import('@/views/docs/DocsPage.vue'),
        },
        {
          // Alias for the old server-rendered home page.
          path: '/index.html',
          redirect: '/',
        },
      ],
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'notfound',
      component: () => import('@/views/NotFound.vue'),
    },
  ],
})

const publicRouteNames = new Set(['login', 'forgot-password', 'reset-password'])

router.beforeEach((to) => {
  const authStore = useAuthStore()
  if (!publicRouteNames.has(to.name) && !authStore.isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  if (to.name === 'login' && authStore.isAuthenticated) {
    return { path: '/' }
  }

  // Mirrors the backend's role tiers (web/auth.go's RequireRead/
  // RequireWrite/RequireAdmin) - a user with no role only gets the
  // dashboard and their own profile; a viewer can look but not write; only
  // admin/operator can navigate to the "new" wizard or admin/* pages.
  if (to.meta?.requiresAdmin && !authStore.isAdmin) {
    return { path: '/' }
  }
  if (to.meta?.requiresWrite && !authStore.canWrite) {
    return { path: '/' }
  }
  if (to.meta?.requiresRead && !authStore.canRead) {
    return { path: '/' }
  }
  if (to.meta?.requiresIpam && !authStore.ipamEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresOrganization && !authStore.organizationEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresOxidized && !authStore.oxidizedEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresNativeAlerts && !authStore.nativeAlertsEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresNativeDashboards && !authStore.nativeDashboardsEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresDnsZones && !authStore.dnsZonesEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresCerts && !authStore.certsEnabled) {
    return { path: '/' }
  }
  if (to.meta?.requiresStorage && !authStore.storageEnabled) {
    return { path: '/' }
  }
})

// Leaving a page with unsaved changes asks first. A query-only change stays
// on the page. Login is skipped: logout already asked, and a session expiry
// redirect should not sit on a second prompt.
router.beforeEach(async (to, from) => {
  if (to.name === 'login' || to.path === from.path) return
  if (!(await confirmDiscard())) return false
})

export default router
