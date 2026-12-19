<script setup>
import { useToast } from '@nuxt/ui/composables'
import { computed, onMounted, ref, watch } from 'vue'
import {
  deleteDevice,
  detachDevice,
  getDevice,
  getDevices,
  getDeviceImpact,
  refreshDeviceInterfaces,
  updateDevice,
  updateDeviceInterfaces,
  getDeviceJournals,
  createDeviceJournal,
  deleteDeviceJournal,
} from '@/api/devices'
import {
  createAddress,
  createInterface,
  deleteAddress,
  deleteInterface,
  getDeviceRoles,
  getDeviceTypes,
  getManufacturers,
  getPlatforms,
  updateAddress,
  updateInterface,
  getAttachments,
} from '@/api/dcim'
import { getSite, getSites } from '@/api/sites'
import {
  createXConnect,
  deleteOpticalPort,
  deleteXConnect,
  listXConnects,
  putOpticalPort,
} from '@/api/optical'
import DcimDetailDialog from '@/components/DcimDetailDialog.vue'
import InterfaceEditorDialog from '@/components/InterfaceEditorDialog.vue'
import OxidizedNodePanel from '@/components/OxidizedNodePanel.vue'
import AttachServiceDialog from '@/components/AttachServiceDialog.vue'
import IpamAddressPicker from '@/components/IpamAddressPicker.vue'
import SiteSelector from '@/components/SiteSelector.vue'
import ServiceEditDialog from '@/components/ServiceEditDialog.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import VlanEditDialog from '@/components/VlanEditDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import { useInterfaceTypes } from '@/composables/useInterfaceTypes'
import { expandInterfaceNames } from '@/utils/interfaceNames'
import { useSearch, valuesText } from '@/utils/search'
import { compareText } from '@/utils/sort'
import { mediaSrc } from '@/utils/media'

defineOptions({ name: 'DeviceDetailDialog' })

const open = defineModel('open', { type: Boolean, default: false })
const props = defineProps({
  deviceId: { type: Number, default: 0 },
})
const emit = defineEmits(['changed'])

const toast = useToast()
const authStore = useAuthStore()
const { ask, confirmDelete } = useConfirm()
const { load: loadInterfaceTypes, typeLabel } = useInterfaceTypes()

const createSaving = ref(false)
const siteSelectorVisible = ref(false)
const selectedSite = ref(null)
const sites = ref([])

function onSiteSelected(site) {
  if (!site) {
    createForm.value.site = ''
    createForm.value.site_id = 0
    selectedSite.value = null
    return
  }
  createForm.value.site = site.name || ''
  createForm.value.site_id = site.id || 0
  const cached = site.id && sites.value.find((s) => s.id === site.id)
  selectedSite.value = cached || site
  if (site.id && !cached) {
    getSite(site.id)
      .then((row) => {
        selectedSite.value = row
        if (!sites.value.some((s) => s.id === row.id)) {
          sites.value = [...sites.value, row]
        }
      })
      .catch(() => {})
  }
}

function clearSite() {
  onSiteSelected(null)
}

function formatCoord(v) {
  if (v == null || v === '' || Number(v) === 0) return ''
  const n = Number(v)
  return Number.isFinite(n) ? String(n) : ''
}

function emptyDeviceForm() {
  return {
    name: '',
    device_type_id: undefined,
    platform_id: 0,
    site: '',
    site_id: 0,
    role: 0,
    status: 'active',
    comments: '',
    description: '',
    serial: '',
    asset_tag: '',
    airflow: '',
    tenant: '',
    cluster_name: '',
    cluster_type: '',
    cluster_group: '',
    host_device_id: 0,
    enabled: true,
    vm: false,
    start_on_boot: 'off',
    vcpus: null,
    memory: null,
    disk: null,
    cf_location: '',
    cf_monitor_icinga: false,
    cf_monitor_librenms: false,
    cf_monitor_grafana: false,
    cf_backup_oxidized: false,
    cf_alarm_interfaces: false,
    cf_alarm_timeperiod: '',
    cf_alarm_destination: '',
    snmp_community: '',
    netconf_port: 0,
    config_context: '',
    optical_kind: 'none',
    create_in_netbox: false,
  }
}

const createForm = ref(emptyDeviceForm())
const manufacturers = ref([])
const deviceTypes = ref([])
const platforms = ref([])
const deviceRoles = ref([])
const deletingDevice = ref(false)
const journals = ref([])
const attachments = ref([])
const journalDraft = ref('')
const journalSaving = ref(false)
const hostDevices = ref([])
const isVM = computed(() => !!(deviceForm.value ? createForm.value.vm : device.value?.vm))
const hostItems = computed(() => [
  { label: '(none)', value: 0 },
  ...hostDevices.value
    .filter((d) => !d.vm && d.id !== device.value?.id)
    .map((d) => ({ label: d.name, value: d.id })),
])
const deviceTypeImages = computed(() => {
  const id = createForm.value.device_type_id || device.value?.device_type_id
  const dt = deviceTypes.value.find((t) => t.id === id)
  return {
    front: mediaSrc(dt?.front_image),
    rear: mediaSrc(dt?.rear_image),
  }
})

const inNetbox = computed(
  () => !!device.value && (!!device.value.netbox_id || device.value.cf_source === 'netbox'),
)
const isLocalDevice = computed(() => device.value && !inNetbox.value)
// Writers edit NetBox devices too. Viewers of a local device still see the form.
const deviceForm = computed(() => isLocalDevice.value || authStore.canWrite)

const manufacturerById = computed(() => {
  const map = new Map()
  for (const m of manufacturers.value) map.set(m.id, m.name)
  return map
})
const deviceTypeItems = computed(() =>
  deviceTypes.value.map((dt) => ({
    label: `${manufacturerById.value.get(dt.manufacturer_id) || '?'} ${dt.model}${dt.vm ? ' (VM)' : ''}`,
    value: dt.id,
  })),
)
const platformItems = computed(() => [
  { label: 'None', value: 0 },
  ...platforms.value.map((p) => ({ label: `${p.name} (${p.slug})`, value: p.id })),
])
function roleName(value) {
  if (value == null || value === '' || value === 0) return ''
  return String(value).trim()
}

const roleItems = computed(() => {
  const items = [{ label: 'None', value: 0 }]
  const seen = new Set()
  const sorted = deviceRoles.value.slice().sort((a, b) => compareText(a.name, b.name))
  for (const role of sorted) {
    const name = (role.name || '').trim()
    if (!name || seen.has(name.toLowerCase())) continue
    seen.add(name.toLowerCase())
    items.push({ label: name, value: name })
  }
  const current = roleName(createForm.value.role)
  if (current && !seen.has(current.toLowerCase())) {
    items.push({ label: current, value: current })
  }
  return items
})
const statusItems = [
  { label: 'active', value: 'active' },
  { label: 'offline', value: 'offline' },
  { label: 'planned', value: 'planned' },
  { label: 'staged', value: 'staged' },
  { label: 'failed', value: 'failed' },
  { label: 'inventory', value: 'inventory' },
  { label: 'decommissioning', value: 'decommissioning' },
]
const opticalKindItems = [
  { label: 'None', value: 'none' },
  { label: 'ROADM', value: 'roadm' },
  { label: 'WDM shelf', value: 'wdm_shelf' },
  { label: 'ILA / amplifier', value: 'ila' },
  { label: 'Passive / ODF', value: 'passive' },
]
const startOnBootItems = [
  { label: 'Off', value: 'off' },
  { label: 'On', value: 'on' },
  { label: 'Last state', value: 'laststate' },
]
const startOnBootLabel = {
  on: 'On',
  off: 'Off',
  laststate: 'Last state',
}

function optionalCount(value) {
  if (value == null || value === '') return 0
  const n = Number(value)
  return Number.isFinite(n) ? n : 0
}

function vmResourcesOk() {
  const checks = [
    ['vCPUs', createForm.value.vcpus],
    ['Memory', createForm.value.memory],
    ['Disk', createForm.value.disk],
  ]
  for (const [label, raw] of checks) {
    if (raw == null || raw === '') continue
    const n = Number(raw)
    if (!Number.isFinite(n) || n <= 0) {
      toast.add({ color: 'error', title: `${label} must be greater than 0` })
      return false
    }
  }
  return true
}

const detailTab = ref('overview')
const vlanEditor = ref(null)
const device = ref(null)
const deviceLoading = ref(false)
const deviceError = ref(null)

const detailTabItems = computed(() => {
  const items = [
    { label: 'Overview', value: 'overview', slot: 'overview' },
    { label: 'Interfaces', value: 'interfaces', slot: 'interfaces' },
    { label: 'VLANs', value: 'vlans', slot: 'vlans' },
  ]
  if (authStore.oxidizedEnabled) {
    items.push({ label: 'Oxidized', value: 'oxidized', slot: 'oxidized' })
  }
  return items
})

const deviceTypeLabel = computed(() => {
  if (!device.value) return ''
  if (deviceForm.value) {
    return (
      deviceTypeItems.value.find((i) => i.value === createForm.value.device_type_id)?.label || ''
    )
  }
  return [device.value.manufacturer, device.value.model_name].filter(Boolean).join(' ')
})

const deviceLocation = computed(() => {
  if (!device.value) return ''
  return (deviceForm.value ? createForm.value.cf_location : device.value.cf_location) || ''
})

function resolveSelectedSite(d) {
  const id = createForm.value.site_id || d?.site_id || 0
  const name = (createForm.value.site || d?.site || '').trim()
  const found =
    (id && sites.value.find((s) => s.id === id)) ||
    (name && sites.value.find((s) => (s.name || '').toLowerCase() === name.toLowerCase())) ||
    null
  selectedSite.value = found
  if (found) {
    createForm.value.site_id = found.id
    createForm.value.site = found.name
  }
}

function deviceWritePayload(form) {
  return {
    name: form.name.trim(),
    device_type_id: form.device_type_id,
    platform_id: form.platform_id || 0,
    site_id: form.site_id || 0,
    site: form.site.trim(),
    role: roleName(form.role),
    status: form.status,
    comments: form.comments.trim(),
    description: (form.description || '').trim(),
    serial: (form.serial || '').trim(),
    asset_tag: form.vm ? '' : (form.asset_tag || '').trim(),
    airflow: form.vm ? '' : (form.airflow || '').trim(),
    tenant: (form.tenant || '').trim(),
    cluster_name: form.vm ? (form.cluster_name || '').trim() : '',
    cluster_type: form.vm ? (form.cluster_type || '').trim() : '',
    cluster_group: form.vm ? (form.cluster_group || '').trim() : '',
    host_device_id: form.vm ? Number(form.host_device_id) || 0 : 0,
    enabled: !!form.enabled,
    vm: !!form.vm,
    start_on_boot: form.vm ? form.start_on_boot || 'off' : '',
    vcpus: form.vm ? optionalCount(form.vcpus) : 0,
    memory: form.vm ? Math.round(optionalCount(form.memory)) : 0,
    disk: form.vm ? Math.round(optionalCount(form.disk)) : 0,
    cf_location: form.cf_location.trim(),
    cf_monitor_icinga: !!form.cf_monitor_icinga,
    cf_monitor_librenms: !!form.cf_monitor_librenms,
    cf_monitor_grafana: !!form.cf_monitor_grafana,
    cf_backup_oxidized: !!form.cf_backup_oxidized,
    cf_alarm_interfaces: !!form.cf_alarm_interfaces,
    cf_alarm_timeperiod: (form.cf_alarm_timeperiod || '').trim(),
    cf_alarm_destination: (form.cf_alarm_destination || '').trim(),
    snmp_community: (form.snmp_community || '').trim(),
    netconf_port: Number(form.netconf_port) || 0,
    config_context: configContextPayload(form.config_context),
    optical_kind: !form.optical_kind || form.optical_kind === 'none' ? '' : form.optical_kind,
    create_in_netbox: !!form.create_in_netbox,
  }
}

function fillFormFromDevice(d) {
  const mfr = manufacturers.value.find((m) => m.name === d.manufacturer)
  const dt = deviceTypes.value.find(
    (t) => t.model === d.model_name && (!mfr || t.manufacturer_id === mfr.id),
  )
  const plat = platforms.value.find((p) => p.slug === d.platform || p.name === d.platform)
  createForm.value = {
    name: d.name ?? '',
    device_type_id: d.device_type_id || dt?.id,
    platform_id: plat?.id || 0,
    site: d.site ?? '',
    site_id: d.site_id || 0,
    role: d.role || 0,
    status: d.status || 'active',
    comments: d.comments ?? '',
    description: d.description ?? '',
    serial: d.serial ?? '',
    asset_tag: d.asset_tag ?? '',
    airflow: d.airflow ?? '',
    tenant: d.tenant ?? '',
    cluster_name: d.cluster_name ?? '',
    cluster_type: d.cluster_type ?? '',
    cluster_group: d.cluster_group ?? '',
    host_device_id: d.host_device_id || 0,
    enabled: d.enabled !== false,
    vm: !!d.vm,
    start_on_boot: d.start_on_boot || 'off',
    vcpus: d.vcpus || null,
    memory: d.memory || null,
    disk: d.disk || null,
    cf_location: d.cf_location ?? '',
    cf_monitor_icinga: !!d.cf_monitor_icinga,
    cf_monitor_librenms: !!d.cf_monitor_librenms,
    cf_monitor_grafana: !!d.cf_monitor_grafana,
    cf_backup_oxidized: !!d.cf_backup_oxidized,
    cf_alarm_interfaces: !!d.cf_alarm_interfaces,
    cf_alarm_timeperiod: d.cf_alarm_timeperiod ?? '',
    cf_alarm_destination: d.cf_alarm_destination ?? '',
    snmp_community: d.snmp_community ?? '',
    netconf_port: d.netconf_port || 0,
    config_context: configContextText(d.config_context),
    optical_kind: d.optical_kind || 'none',
    create_in_netbox: authStore.netboxEnabled && !d.netbox_id && d.cf_source !== 'netbox',
  }
}

function configContextText(value) {
  if (!value || (typeof value === 'object' && !Object.keys(value).length)) return ''
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return ''
  }
}

function configContextPayload(text) {
  const raw = (text || '').trim()
  if (!raw) return {}
  try {
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

async function detachFromNetbox() {
  if (!device.value) return
  const name = device.value.name || createForm.value.name
  if (
    !(await ask({
      title: 'Detach',
      message: `Detach ${name} from NetBox?`,
      detail:
        'Factum keeps the device. A later NetBox sync creates a second device, because sync matches on the NetBox id.',
    }))
  ) {
    return
  }
  detachDevice(device.value.id)
    .then((row) => {
      device.value = row
      fillFormFromDevice(row)
      emit('changed')
      toast.add({ color: 'success', title: 'Detached from NetBox' })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Detach failed',
        description: err?.response?.data?.error,
      })
    })
}

function saveLocalDevice() {
  if (!device.value) return
  if (!createForm.value.name.trim()) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  if (!device.value.vm && !createForm.value.device_type_id) {
    toast.add({ color: 'error', title: 'Device type is required' })
    return
  }
  if (device.value.vm && !vmResourcesOk()) return
  createSaving.value = true
  updateDevice(device.value.id, deviceWritePayload(createForm.value))
    .then((data) => {
      device.value = data
      snapshotDescriptions()
      emit('changed')
      toast.add({ color: 'success', title: 'Device saved', duration: 3000 })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Save failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      createSaving.value = false
    })
}

async function removeLocalDevice() {
  if (!device.value) return
  const name = device.value.name || createForm.value.name
  if (!(await confirmDelete(`device ${name}`))) return
  deletingDevice.value = true
  deleteDevice(device.value.id)
    .then(() => {
      open.value = false
      emit('changed')
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Delete failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      deletingDevice.value = false
    })
}

function statusColor(status) {
  switch ((status ?? '').toLowerCase()) {
    case 'active':
      return 'success'
    case 'offline':
    case 'failed':
    case 'decommissioning':
      return 'error'
    case 'staged':
    case 'planned':
      return 'warning'
    default:
      return 'neutral'
  }
}

// Compact VLAN summary for the interfaces table: switchport mode + up to
// maxShown VID numbers (untagged first, then tagged), with "…" when truncated.
const VLAN_SUMMARY_MAX = 3

function switchportModeLabel(mode) {
  switch ((mode ?? '').toLowerCase()) {
    case 'access':
      return 'access'
    case 'trunk':
      return 'trunk'
    case 'dot1q-tunnel':
      return 'qinq'
    default:
      return mode || ''
  }
}

function interfaceVlanIds(iface) {
  const ids = []
  if (iface.untagged_vlan) ids.push(iface.untagged_vlan)
  for (const vid of iface.tagged_vlans ?? []) {
    if (vid && vid !== iface.untagged_vlan) ids.push(vid)
  }
  return ids
}

function isSwitchport(iface) {
  const mode = (iface?.switchport_mode ?? '').toLowerCase()
  return mode === 'access' || mode === 'trunk' || mode === 'dot1q-tunnel'
}

function vlanSummary(iface) {
  // L3 ports ("no switchport" on EOS/VRP/Cisco SMB) have no traditional VLAN
  // membership - leave the cell empty even if stale untagged/tagged data
  // is still present on the record.
  if (!isSwitchport(iface)) return { text: '', title: '' }

  const mode = switchportModeLabel(iface.switchport_mode)
  const ids = interfaceVlanIds(iface)

  const fullList = ids.join(', ')
  const shown =
    ids.length > VLAN_SUMMARY_MAX ? `${ids.slice(0, VLAN_SUMMARY_MAX).join(', ')}…` : fullList

  const text = [mode, shown].filter(Boolean).join(' ')
  const titleParts = []
  if (mode) titleParts.push(`mode: ${mode}`)
  if (iface.untagged_vlan) {
    titleParts.push(
      mode === 'qinq' ? `s-vlan: ${iface.untagged_vlan}` : `untagged: ${iface.untagged_vlan}`,
    )
  }
  if ((iface.tagged_vlans ?? []).length) {
    titleParts.push(`tagged: ${(iface.tagged_vlans ?? []).join(', ')}`)
  }
  return { text, title: titleParts.join('\n') }
}

function isDescriptionChanged(iface) {
  return iface.description !== originalDescriptions.value.get(iface.id)
}

// Snapshot of each interface's description as last loaded/saved, so Update
// can tell which rows were actually edited in the datatable and only push
// those out to the device/Netbox.
const originalDescriptions = ref(new Map())

const interfacesDirty = computed(() =>
  (device.value?.interfaces ?? []).some((iface) => isDescriptionChanged(iface)),
)

function snapshotDescriptions() {
  originalDescriptions.value = new Map(
    (device.value?.interfaces ?? []).map((iface) => [iface.id, iface.description]),
  )
}

const deviceImpact = ref(null)
const xconnects = ref([])
const xcKind = ref('tributary')
const xcA = ref(null)
const xcB = ref(null)

// Intra-device optical xconnects (tributary, add/drop, express, passthrough)
// only apply to classified optical chassis — not packet routers/switches.
function chassisMemberRole(member) {
  if (!member) return ''
  if (member.master) return 'shelf controller'
  return member.position ? `degree ${member.position}` : 'degree'
}

const isOpticalDevice = computed(() => {
  const kind = (device.value?.optical_kind ?? '').toLowerCase()
  return ['roadm', 'wdm_shelf', 'ila', 'passive'].includes(kind)
})

const xcKindItems = computed(() => {
  switch ((device.value?.optical_kind ?? '').toLowerCase()) {
    case 'roadm':
      // Combo ROADMs may also host TXP cards, so tributary stays available.
      return [
        { label: 'Tributary', value: 'tributary' },
        { label: 'Add/drop', value: 'roadm_adddrop' },
        { label: 'Express', value: 'roadm_express' },
      ]
    case 'wdm_shelf':
      return [{ label: 'Tributary', value: 'tributary' }]
    case 'ila':
    case 'passive':
      return [{ label: 'Passthrough', value: 'passthrough' }]
    default:
      return []
  }
})

const xcKindLabels = {
  tributary: 'Tributary',
  roadm_adddrop: 'Add/drop',
  roadm_express: 'Express',
  passthrough: 'Passthrough',
}

function defaultXcKind(opticalKind) {
  switch ((opticalKind ?? '').toLowerCase()) {
    case 'roadm':
      return 'roadm_adddrop'
    case 'ila':
    case 'passive':
      return 'passthrough'
    default:
      return 'tributary'
  }
}

function interfaceNameById(id) {
  return (device.value?.interfaces ?? []).find((i) => i.id === id)?.name ?? `#${id}`
}

const xcInterfaceItems = computed(() =>
  (device.value?.interfaces ?? []).map((i) => ({ label: i.name, value: i.id })),
)

watch(xcKind, () => {
  xcA.value = null
  xcB.value = null
})

function resetXcForm(opticalKind) {
  xcKind.value = defaultXcKind(opticalKind)
  xcA.value = null
  xcB.value = null
}

function addXConnect() {
  if (!device.value || !xcA.value || !xcB.value) return
  createXConnect({
    device_id: device.value.id,
    kind: xcKind.value,
    interface_a_id: xcA.value,
    interface_b_id: xcB.value,
  })
    .then(() => {
      xcA.value = null
      xcB.value = null
      loadXConnects(device.value.id)
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'XConnect failed',
        description: err?.response?.data?.error,
      })
    })
}

const opticalRoles = [
  { label: '—', value: '' },
  { label: 'TXP client', value: 'txp_client' },
  { label: 'TXP line', value: 'txp_line' },
  { label: 'ROADM add/drop', value: 'roadm_adddrop' },
  { label: 'ROADM degree', value: 'roadm_degree' },
  { label: 'Fiber port', value: 'fiber_port' },
]

function savePortRole(iface, role) {
  if (!role) {
    deleteOpticalPort(iface.id).then(() => {
      iface.optical = null
    })
    return
  }
  putOpticalPort(iface.id, { role, freq_hz: iface.optical?.freq_hz || 0 }).then((p) => {
    iface.optical = p
  })
}

function loadXConnects(id) {
  if (!authStore.opticalEnabled) return
  listXConnects(id).then((data) => {
    xconnects.value = data ?? []
  })
}

async function removeXConnect(x) {
  const label = `${xcKindLabels[x.kind] || x.kind} · ${interfaceNameById(x.interface_a_id)} ↔ ${interfaceNameById(x.interface_b_id)}`
  if (!(await confirmDelete(`cross-connect ${label}`))) return
  deleteXConnect(x.id).then(() => loadXConnects(device.value?.id))
}

function loadDevice(row) {
  const id = row?.id
  if (!id) return
  const same = device.value?.id === id
  if (!same) {
    device.value = null
    deviceImpact.value = null
    xconnects.value = []
  }
  deviceError.value = null
  deviceLoading.value = !same
  getDeviceImpact(id)
    .then((imp) => {
      deviceImpact.value = imp
    })
    .catch(() => {})
  loadXConnects(id)
  loadJournals(id)
  loadAttachments(id)
  getDevice(id)
    .then((data) => {
      device.value = data
      snapshotDescriptions()
      resetXcForm(data.optical_kind)
      Promise.all([
        getManufacturers(),
        getDeviceTypes(),
        getPlatforms(),
        getSites(),
        getDeviceRoles(),
      ])
        .then(([mfrs, types, plats, siteRows, roleRows]) => {
          manufacturers.value = mfrs ?? []
          deviceTypes.value = types ?? []
          platforms.value = plats ?? []
          sites.value = siteRows ?? []
          deviceRoles.value = roleRows ?? []
          fillFormFromDevice(data)
          resolveSelectedSite(data)
        })
        .catch(() => {
          fillFormFromDevice(data)
          resolveSelectedSite(data)
        })
    })
    .catch(() => {
      if (!same) deviceError.value = 'Failed to load device.'
    })
    .finally(() => {
      deviceLoading.value = false
    })
}

const refreshingInterfaces = ref(false)
const updatingInterfaces = ref(false)

const ifaceFormOpen = ref(false)
const ifaceSaving = ref(false)
const ifaceDeleting = ref(false)
const ifaceEditingId = ref(null)
const ifaceForm = ref(emptyIfaceForm())
const ifaceDialogTitle = computed(() => (ifaceEditingId.value ? 'Edit interface' : 'New interface'))
const ifaceFormWritable = computed(() => authStore.canWrite)

function emptyIfaceForm() {
  return {
    name: '',
    type: '1000base-t',
    label: '',
    description: '',
    vrf: '',
    enabled: true,
    mac_address: '',
    mtu: null,
    speed: null,
    duplex: '',
    wwn: '',
    mgmt_only: false,
  }
}

function openNewIface() {
  ifaceEditingId.value = null
  ifaceForm.value = emptyIfaceForm()
  ifaceFormOpen.value = true
}

function openEditIface(iface) {
  ifaceEditingId.value = iface.id
  ifaceForm.value = {
    name: iface.name ?? '',
    type: iface.type || 'other',
    label: iface.label ?? '',
    description: iface.description ?? '',
    vrf: iface.vrf ?? '',
    enabled: !!iface.enabled,
    mac_address: iface.mac_address ?? '',
    mtu: iface.mtu || null,
    speed: iface.speed || null,
    duplex: iface.duplex ?? '',
    wwn: iface.wwn ?? '',
    mgmt_only: !!iface.mgmt_only,
  }
  ifaceFormOpen.value = true
}

async function saveIface() {
  if (!device.value) return
  if (!ifaceFormWritable.value) return
  let names
  try {
    names = ifaceEditingId.value
      ? [ifaceForm.value.name.trim()].filter(Boolean)
      : expandInterfaceNames(ifaceForm.value.name)
  } catch (err) {
    toast.add({ color: 'error', title: 'Invalid name', description: err.message })
    return
  }
  if (!names.length) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  if (!ifaceEditingId.value) {
    const existing = new Set((device.value.interfaces ?? []).map((i) => i.name))
    const clash = names.filter((n) => existing.has(n))
    if (clash.length) {
      toast.add({
        color: 'error',
        title: 'Interface name already exists',
        description: clash.slice(0, 8).join(', ') + (clash.length > 8 ? '…' : ''),
      })
      return
    }
  }
  ifaceSaving.value = true
  const payload = {
    device_id: device.value.id,
    type: ifaceForm.value.type,
    label: ifaceForm.value.label.trim(),
    description: ifaceForm.value.description.trim(),
    vrf: ifaceForm.value.vrf.trim(),
    enabled: ifaceForm.value.enabled,
    mac_address: (ifaceForm.value.mac_address || '').trim(),
    mtu: ifaceForm.value.mtu === '' || ifaceForm.value.mtu == null ? null : Number(ifaceForm.value.mtu),
    speed:
      ifaceForm.value.speed === '' || ifaceForm.value.speed == null
        ? null
        : Number(ifaceForm.value.speed),
    duplex: (ifaceForm.value.duplex || '').trim(),
    wwn: (ifaceForm.value.wwn || '').trim(),
    mgmt_only: !!ifaceForm.value.mgmt_only,
  }
  try {
    if (ifaceEditingId.value) {
      await updateInterface(ifaceEditingId.value, { ...payload, name: names[0] })
    } else {
      for (const name of names) {
        await createInterface({ ...payload, name })
      }
    }
    ifaceFormOpen.value = false
    reloadDeviceInterfaces()
  } catch (err) {
    toast.add({
      color: 'error',
      title: ifaceEditingId.value ? 'Update failed' : 'Create failed',
      description: err.response?.data?.error ?? err.message,
    })
    if (!ifaceEditingId.value) reloadDeviceInterfaces()
  } finally {
    ifaceSaving.value = false
  }
}

const addrFormOpen = ref(false)
const addrPickerOpen = ref(false)
const addrSaving = ref(false)
const addrDeleting = ref(false)
const addrEditingId = ref(null)
const addrForm = ref({
  interface_id: 0,
  interface_name: '',
  address: '',
  dns_name: '',
  vrf: '',
  role: '',
  management: false,
  netbox: false,
  netbox_id: 0,
})
const addrDialogTitle = computed(() =>
  addrEditingId.value
    ? `Edit IP address on ${addrForm.value.interface_name || 'interface'}`
    : `Add IP address on ${addrForm.value.interface_name || 'interface'}`,
)

function isManagementAddr(addr) {
  const d = device.value
  if (!d || !addr) return false
  const ids = [d.primary_ipv4_id, d.primary_ipv6_id]
  if (addr.id && ids.includes(addr.id)) return true
  if (addr.netbox_id && ids.includes(addr.netbox_id)) return true
  const a = addr.address || ''
  return !!a && (a === d.primary_ipv4 || a === d.primary_ipv6)
}

function openAddAddr(iface) {
  addrEditingId.value = null
  addrForm.value = {
    interface_id: iface.id,
    interface_name: iface.name,
    address: '',
    dns_name: '',
    vrf: iface.vrf ?? '',
    role: '',
    management: false,
    netbox: authStore.netboxEnabled,
    netbox_id: 0,
  }
  addrFormOpen.value = true
  if (authStore.ipamEnabled) addrPickerOpen.value = true
}

function openEditAddr(iface, addr) {
  addrEditingId.value = addr.id
  addrForm.value = {
    interface_id: iface.id,
    interface_name: iface.name,
    address: addr.address ?? '',
    dns_name: addr.dns_name ?? '',
    vrf: addr.vrf ?? '',
    role: addr.role ?? '',
    management: isManagementAddr(addr),
    netbox: !!addr.netbox_id,
    netbox_id: addr.netbox_id || 0,
  }
  addrFormOpen.value = true
}

function onPickAddr(sel) {
  addrForm.value.address = sel.address ?? ''
  if (sel.vrf != null) addrForm.value.vrf = sel.vrf
}

const primaryWarnOpen = ref(false)

function wouldHavePrimary() {
  if (addrForm.value.management) return true
  const d = device.value
  if (!d) return false
  const v4 = (d.primary_ipv4 || '').trim()
  const v6 = (d.primary_ipv6 || '').trim()
  const addr = addrForm.value.address.trim()
  const editingV4 =
    addr && (addr === v4 || (addrEditingId.value && addrEditingId.value === d.primary_ipv4_id))
  const editingV6 =
    addr && (addr === v6 || (addrEditingId.value && addrEditingId.value === d.primary_ipv6_id))
  return (!!v4 && !editingV4) || (!!v6 && !editingV6)
}

function saveNewAddr() {
  if (!addrForm.value.address.trim()) {
    toast.add({ color: 'error', title: 'Address is required' })
    return
  }
  if (!wouldHavePrimary()) {
    primaryWarnOpen.value = true
    return
  }
  commitAddr()
}

function continueWithoutPrimary() {
  primaryWarnOpen.value = false
  commitAddr()
}

function commitAddr() {
  addrSaving.value = true
  const payload = {
    interface_id: addrForm.value.interface_id,
    address: addrForm.value.address.trim(),
    dns_name: addrForm.value.dns_name.trim(),
    vrf: addrForm.value.vrf.trim(),
    role: addrForm.value.role.trim(),
    management: !!addrForm.value.management,
    netbox: !!addrForm.value.netbox || !!addrForm.value.netbox_id,
  }
  const req = addrEditingId.value
    ? updateAddress(addrEditingId.value, payload)
    : createAddress(payload)
  req
    .then(() => {
      addrFormOpen.value = false
      reloadDeviceInterfaces()
      emit('changed')
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: addrEditingId.value ? 'Update address failed' : 'Add address failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      addrSaving.value = false
    })
}

function removeAddr(addr) {
  addrDeleting.value = true
  deleteAddress(addr.id)
    .then(() => {
      if (addrEditingId.value === addr.id) addrFormOpen.value = false
      reloadDeviceInterfaces()
      emit('changed')
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Delete failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      addrDeleting.value = false
    })
}

async function removeIface() {
  if (!ifaceEditingId.value) return
  if (!(await confirmDelete(`interface ${ifaceForm.value.name}`))) return
  const id = ifaceEditingId.value
  ifaceDeleting.value = true
  deleteInterface(id)
    .then(() => {
      ifaceFormOpen.value = false
      reloadDeviceInterfaces()
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Delete failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      ifaceDeleting.value = false
    })
}

const interfaceSorting = ref([{ id: 'name', desc: false }])
const interfaceColumns = computed(() => {
  const cols = [{ id: 'actions', header: '' }]
  cols.push(
    { accessorKey: 'name', header: 'Name' },
    { accessorKey: 'type', header: 'Type' },
    { accessorKey: 'mac_address', header: 'MAC' },
    { accessorKey: 'description', header: 'Description' },
    { id: 'vlans', header: 'VLANs' },
  )
  if (authStore.opticalEnabled && isOpticalDevice.value) {
    cols.push({ id: 'optical', header: 'Optical' })
  }
  cols.push(
    { id: 'services', header: 'Services' },
    { accessorKey: 'vrf', header: 'VRF' },
    { id: 'addresses', header: 'Addresses' },
  )
  return cols
})

const {
  search: ifaceSearch,
  words: ifaceWords,
  filtered: filteredIfaces,
} = useSearch(
  () => device.value?.interfaces ?? [],
  (row) =>
    valuesText(
      row.name,
      typeLabel(row.type),
      row.description,
      row.vrf,
      vlanSummary(row).text,
      (row.services ?? []).map((s) => s.service_id),
      (row.addresses ?? []).map((a) => a.address),
      row.optical?.role,
    ),
)
const ifaceEmpty = computed(() => {
  const n = device.value?.interfaces?.length ?? 0
  if (ifaceWords.value.length && n) return 'Nothing matches the search.'
  return 'No interfaces stored for this device.'
})

async function removeEditingAddr() {
  if (!addrEditingId.value) return
  if (!(await confirmDelete(`address ${addrForm.value.address}`))) return
  removeAddr({ id: addrEditingId.value })
}

const serviceDialogOpen = ref(false)
const editingServiceId = ref(null)
const attachOpen = ref(false)
const attachTarget = ref(null)

function openService(id) {
  editingServiceId.value = id
  serviceDialogOpen.value = true
}

function openAttach(iface) {
  attachTarget.value = {
    deviceId: device.value?.id,
    deviceName: device.value?.name,
    interfaceId: iface.id,
    interfaceName: iface.name,
  }
  attachOpen.value = true
}

// A service edit (e.g. changing an ELINE's endpoints) can change which
// interfaces it's linked to, so refresh the currently open device's
// interfaces to keep the Services column in sync.
function loadJournals(id) {
  getDeviceJournals(id)
    .then((rows) => {
      journals.value = rows ?? []
    })
    .catch(() => {
      journals.value = []
    })
}

function loadAttachments(id) {
  getAttachments('device', id)
    .then((rows) => {
      attachments.value = rows ?? []
    })
    .catch(() => {
      attachments.value = []
    })
  getDevices()
    .then((rows) => {
      hostDevices.value = rows ?? []
    })
    .catch(() => {
      hostDevices.value = []
    })
}

async function addJournal() {
  if (!device.value || !journalDraft.value.trim()) return
  journalSaving.value = true
  try {
    await createDeviceJournal(device.value.id, { kind: 'info', comments: journalDraft.value.trim() })
    journalDraft.value = ''
    loadJournals(device.value.id)
  } catch (err) {
    toast.add({
      color: 'error',
      title: 'Could not add journal',
      description: err?.response?.data?.error,
    })
  } finally {
    journalSaving.value = false
  }
}

async function removeJournal(entry) {
  if (!device.value) return
  const label = (entry.comments || 'journal entry').trim().slice(0, 80)
  if (!(await confirmDelete(`journal entry ${label}`))) return
  deleteDeviceJournal(device.value.id, entry.id)
    .then(() => loadJournals(device.value.id))
    .catch((err) =>
      toast.add({
        color: 'error',
        title: 'Could not delete journal',
        description: err?.response?.data?.error,
      }),
    )
}

function reloadDeviceInterfaces() {
  if (device.value) loadDevice(device.value)
}

// VLAN save returns the already-refreshed device (post netbox.SyncDB) - apply
// it in place so the open interfaces dialog picks up the new assignments
// without blanking the table for a second GET.
function onVlanSaved(updated) {
  if (updated?.id) {
    device.value = updated
    snapshotDescriptions()
    return
  }
  reloadDeviceInterfaces()
}

const supportedDriverPlatforms = ['eos', 'sros', 'sros-md', 'ios-xr', 'vrp', 'ciscosmb']
const isSupportedDriverPlatform = computed(() =>
  supportedDriverPlatforms.includes((device.value?.platform ?? '').toLowerCase()),
)
const canUseDriver = computed(
  () =>
    authStore.canWrite &&
    isSupportedDriverPlatform.value &&
    !refreshingInterfaces.value &&
    !updatingInterfaces.value,
)

// Platforms whose driver can push switchport/VLAN config to the device
// (see globalVlanPlatforms in web/handle_device_interfaces.go) - they model
// VLANs as a device-wide VLAN database, unlike sros/sros-md/ios-xr which
// have no per-interface global-VLAN concept at all.
const globalVlanPlatforms = ['eos', 'vrp', 'ciscosmb']
const isGlobalVlanPlatform = computed(() =>
  globalVlanPlatforms.includes((device.value?.platform ?? '').toLowerCase()),
)

const vlanDirty = computed(() => !!vlanEditor.value?.hasChanges)
const detailDirty = computed(() => interfacesDirty.value || vlanDirty.value)

function refreshInterfaces() {
  if (!device.value) return
  refreshingInterfaces.value = true
  refreshDeviceInterfaces(device.value.id)
    .then((data) => {
      device.value = data
      snapshotDescriptions()
      toast.add({
        color: 'success',
        title: 'Interfaces refreshed',
        description: 'Interfaces were reloaded from the device.',
        duration: 3000,
      })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Refresh failed',
        description: err.response?.data?.error ?? 'Failed to refresh interfaces from the device.',
        duration: 4000,
      })
    })
    .finally(() => {
      refreshingInterfaces.value = false
    })
}

function updateInterfaces() {
  if (!device.value) return
  const interfaces = (device.value.interfaces ?? [])
    .filter((iface) => iface.description !== originalDescriptions.value.get(iface.id))
    .map((iface) => ({ id: iface.id, description: iface.description }))
  if (!interfaces.length) {
    toast.add({
      color: 'info',
      title: 'Nothing to update',
      description: 'No interface descriptions were changed.',
      duration: 3000,
    })
    return
  }
  updatingInterfaces.value = true
  updateDeviceInterfaces(device.value.id, interfaces)
    .then((data) => {
      device.value = data
      snapshotDescriptions()
      toast.add({
        color: 'success',
        title: 'Interfaces updated',
        description: 'Descriptions were pushed to the device.',
        duration: 3000,
      })
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Update failed',
        description: err.response?.data?.error ?? 'Failed to update interfaces on the device.',
        duration: 4000,
      })
    })
    .finally(() => {
      updatingInterfaces.value = false
    })
}

watch(
  () => (open.value ? Number(props.deviceId) || 0 : 0),
  (id, prev) => {
    if (!id) return
    if (id !== prev) detailTab.value = 'overview'
    loadDevice({ id })
  },
)

onMounted(() => {
  loadInterfaceTypes()
})
</script>

<template>
  <DcimDetailDialog
    v-model:open="open"
    v-model:tab="detailTab"
    :tabs="detailTabItems"
    :loading="deviceLoading"
    :error="deviceError"
    :ready="!!device"
    :dirty="detailDirty"
    :title="device?.name ?? 'Device'"
  >
    <template #title>
      <div class="flex min-w-0 flex-wrap items-baseline gap-x-4 gap-y-0.5 pr-2">
        <span class="truncate">{{ device?.name ?? 'Device' }}</span>
        <UBadge
          v-if="device"
          class="self-center font-normal"
          :label="inNetbox ? 'In NetBox' : 'Not in NetBox'"
          :color="inNetbox ? 'info' : 'neutral'"
          variant="subtle"
        />
        <span v-if="device" class="inline-flex items-center gap-2 self-center">
          <span class="text-sm font-bold whitespace-nowrap">Type</span>
          <UBadge
            class="font-normal"
            :label="device.vm ? 'VM' : 'Device'"
            :color="device.vm ? 'warning' : 'neutral'"
            variant="subtle"
          />
        </span>
        <span
          v-if="deviceTypeLabel"
          class="text-sm font-normal text-muted-color truncate"
          :title="deviceTypeLabel"
          >{{ deviceTypeLabel }}</span
        >
        <span
          v-if="deviceLocation"
          class="text-sm font-normal text-muted-color truncate"
          :title="deviceLocation"
          >{{ deviceLocation }}</span
        >
      </div>
    </template>
    <template #overview>
      <div class="grid grid-cols-[9rem_minmax(0,1fr)] items-center gap-y-3 gap-x-3">
        <template v-if="isLocalDevice && authStore.canWrite && authStore.netboxEnabled">
          <span class="font-bold whitespace-nowrap">NetBox</span>
          <UCheckbox v-model="createForm.create_in_netbox" label="Also create in NetBox" />
        </template>
        <template v-if="inNetbox && authStore.canWrite">
          <span class="font-bold whitespace-nowrap">NetBox</span>
          <UButton
            label="Detach"
            variant="outline"
            color="neutral"
            size="sm"
            @click="detachFromNetbox"
          />
        </template>

        <span class="font-bold whitespace-nowrap">Status</span>
        <div class="flex flex-wrap items-center gap-2">
          <UBadge
            v-if="deviceForm ? createForm.status : device.status"
            :label="deviceForm ? createForm.status : device.status"
            :color="statusColor(deviceForm ? createForm.status : device.status)"
            variant="subtle"
          />
          <UBadge
            v-if="!(deviceForm ? createForm.enabled : device.enabled)"
            label="Disabled"
            color="neutral"
            variant="subtle"
          />
          <UBadge
            v-if="!isLocalDevice && device.optical_kind"
            :label="device.optical_kind"
            color="info"
            variant="subtle"
          />
          <span
            v-if="!isLocalDevice && !device.status && device.enabled && !device.optical_kind"
            class="text-muted-color"
            >—</span
          >
        </div>

        <template v-if="deviceForm">
          <label for="device-enabled" class="font-bold whitespace-nowrap">Enabled</label>
          <USwitch id="device-enabled" v-model="createForm.enabled" />
        </template>

        <template v-if="deviceImpact">
          <span class="font-bold whitespace-nowrap">Affected</span>
          <span class="min-w-0">{{
            `${deviceImpact.service_count} services / ${deviceImpact.customer_count} customers`
          }}</span>
        </template>

        <label for="device-name" class="font-bold whitespace-nowrap">Name</label>
        <UInput v-if="deviceForm" id="device-name" v-model="createForm.name" class="w-full" />
        <UInput v-else id="device-name" :model-value="device.name || ''" disabled class="w-full" />

        <label class="font-bold whitespace-nowrap">Site</label>
        <div class="min-w-0 flex items-center gap-2">
          <div class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 text-sm">
            <template v-if="selectedSite">
              <span class="font-medium">{{ selectedSite.name }}</span>
              <span
                v-if="formatCoord(selectedSite.latitude) || formatCoord(selectedSite.longitude)"
                class="text-muted-color"
              >
                {{ formatCoord(selectedSite.latitude) || '—' }},
                {{ formatCoord(selectedSite.longitude) || '—' }}
              </span>
            </template>
            <span v-else class="text-muted-color">{{ device.site || 'No site' }}</span>
          </div>
          <template v-if="deviceForm && authStore.canWrite">
            <UButton
              icon="i-lucide-map-pin"
              label="Browse"
              variant="outline"
              color="neutral"
              @click="siteSelectorVisible = true"
            />
            <UButton
              v-if="selectedSite || createForm.site"
              label="Clear"
              variant="ghost"
              color="neutral"
              @click="clearSite"
            />
          </template>
        </div>

        <label for="device-role" class="font-bold whitespace-nowrap">Role</label>
        <USelect
          v-if="deviceForm"
          id="device-role"
          v-model="createForm.role"
          :items="roleItems"
          class="w-full"
        />
        <UInput v-else id="device-role" :model-value="device.role || ''" disabled class="w-full" />

        <template v-if="!isLocalDevice && device.virtual_chassis">
          <span class="font-bold whitespace-nowrap">Virtual chassis</span>
          <div class="min-w-0 text-sm">
            <div>
              <span class="font-medium">{{ device.virtual_chassis.name }}</span>
              <span class="text-muted-color">
                ·
                {{
                  chassisMemberRole({
                    master: device.virtual_chassis.master,
                    position: device.vc_position,
                  })
                }}
              </span>
            </div>
            <ul v-if="device.virtual_chassis.members?.length" class="mt-1 space-y-0.5">
              <li v-for="member in device.virtual_chassis.members" :key="member.device_id">
                <span :class="member.device_id === device.id ? 'font-medium' : ''">{{
                  member.name
                }}</span>
                <span class="text-muted-color"> · {{ chassisMemberRole(member) }}</span>
              </li>
            </ul>
          </div>
        </template>

        <template v-if="!device.vm">
          <label for="device-type" class="font-bold whitespace-nowrap">Device type</label>
          <USelect
            v-if="deviceForm"
            id="device-type"
            v-model="createForm.device_type_id"
            :items="deviceTypeItems"
            class="w-full"
          />
          <UInput
            v-else
            id="device-type"
            :model-value="[device.manufacturer, device.model_name].filter(Boolean).join(' ') || ''"
            disabled
            class="w-full"
          />
        </template>
        <template v-else>
          <label for="device-start-on-boot" class="font-bold whitespace-nowrap"
            >Start on boot</label
          >
          <USelect
            v-if="deviceForm"
            id="device-start-on-boot"
            v-model="createForm.start_on_boot"
            :items="startOnBootItems"
            class="w-full"
          />
          <UInput
            v-else
            id="device-start-on-boot"
            :model-value="startOnBootLabel[device.start_on_boot] || device.start_on_boot || 'Off'"
            disabled
            class="w-full"
          />
          <label for="device-vcpus" class="font-bold whitespace-nowrap">vCPUs</label>
          <UInput
            v-if="deviceForm"
            id="device-vcpus"
            v-model="createForm.vcpus"
            type="number"
            min="0"
            step="0.01"
            class="w-full"
          />
          <UInput
            v-else
            id="device-vcpus"
            :model-value="device.vcpus || ''"
            disabled
            class="w-full"
          />
          <label for="device-memory" class="font-bold whitespace-nowrap">Memory (MB)</label>
          <UInput
            v-if="deviceForm"
            id="device-memory"
            v-model="createForm.memory"
            type="number"
            min="0"
            step="1"
            class="w-full"
          />
          <UInput
            v-else
            id="device-memory"
            :model-value="device.memory || ''"
            disabled
            class="w-full"
          />
          <label for="device-disk" class="font-bold whitespace-nowrap">Disk (MB)</label>
          <UInput
            v-if="deviceForm"
            id="device-disk"
            v-model="createForm.disk"
            type="number"
            min="0"
            step="1"
            class="w-full"
          />
          <UInput
            v-else
            id="device-disk"
            :model-value="device.disk || ''"
            disabled
            class="w-full"
          />
        </template>

        <label for="device-platform" class="font-bold whitespace-nowrap">Platform</label>
        <USelect
          v-if="deviceForm"
          id="device-platform"
          v-model="createForm.platform_id"
          :items="platformItems"
          class="w-full"
        />
        <UInput
          v-else
          id="device-platform"
          :model-value="device.platform || ''"
          disabled
          class="w-full"
        />

        <template v-if="deviceForm">
          <label for="device-status" class="font-bold whitespace-nowrap">Status</label>
          <USelect
            id="device-status"
            v-model="createForm.status"
            :items="statusItems"
            class="w-full"
          />
        </template>

        <label for="device-ipv4" class="font-bold whitespace-nowrap">Primary IPv4</label>
        <UInput
          id="device-ipv4"
          :model-value="device.primary_ipv4 || ''"
          disabled
          class="w-full font-mono"
          title="Set from a management IP address on an interface"
        />

        <label for="device-ipv6" class="font-bold whitespace-nowrap">Primary IPv6</label>
        <UInput
          id="device-ipv6"
          :model-value="device.primary_ipv6 || ''"
          disabled
          class="w-full font-mono"
          title="Set from a management IP address on an interface"
        />

        <label for="device-location" class="font-bold whitespace-nowrap">Location</label>
        <UInput
          v-if="deviceForm"
          id="device-location"
          v-model="createForm.cf_location"
          class="w-full"
        />
        <UInput
          v-else
          id="device-location"
          :model-value="device.cf_location || ''"
          disabled
          class="w-full"
        />

        <template v-if="authStore.opticalEnabled">
          <label for="device-optical-kind" class="font-bold whitespace-nowrap">Optical kind</label>
          <USelect
            v-if="deviceForm"
            id="device-optical-kind"
            v-model="createForm.optical_kind"
            :items="opticalKindItems"
            class="w-full"
          />
          <UInput
            v-else
            id="device-optical-kind"
            :model-value="device.optical_kind || ''"
            disabled
            class="w-full"
          />
        </template>

        <label for="device-description" class="font-bold whitespace-nowrap">Description</label>
        <UInput
          v-if="deviceForm"
          id="device-description"
          v-model="createForm.description"
          class="w-full"
        />
        <UInput
          v-else
          id="device-description"
          :model-value="device.description || ''"
          disabled
          class="w-full"
        />

        <label for="device-tenant" class="font-bold whitespace-nowrap">Tenant</label>
        <UInput v-if="deviceForm" id="device-tenant" v-model="createForm.tenant" class="w-full" />
        <UInput
          v-else
          id="device-tenant"
          :model-value="device.tenant || ''"
          disabled
          class="w-full"
        />

        <label for="device-serial" class="font-bold whitespace-nowrap">Serial</label>
        <UInput v-if="deviceForm" id="device-serial" v-model="createForm.serial" class="w-full" />
        <UInput
          v-else
          id="device-serial"
          :model-value="device.serial || ''"
          disabled
          class="w-full"
        />

        <template v-if="!isVM">
          <label for="device-asset-tag" class="font-bold whitespace-nowrap">Asset tag</label>
          <UInput
            v-if="deviceForm"
            id="device-asset-tag"
            v-model="createForm.asset_tag"
            class="w-full"
          />
          <UInput
            v-else
            id="device-asset-tag"
            :model-value="device.asset_tag || ''"
            disabled
            class="w-full"
          />
          <label for="device-airflow" class="font-bold whitespace-nowrap">Airflow</label>
          <UInput v-if="deviceForm" id="device-airflow" v-model="createForm.airflow" class="w-full" />
          <UInput
            v-else
            id="device-airflow"
            :model-value="device.airflow || ''"
            disabled
            class="w-full"
          />
          <label for="device-oob" class="font-bold whitespace-nowrap">OOB IP</label>
          <UInput id="device-oob" :model-value="device.oob_ip || ''" disabled class="w-full font-mono" />
          <label for="device-rack" class="font-bold whitespace-nowrap">Rack</label>
          <UInput
            id="device-rack"
            :model-value="[device.rack_name, device.rack_face, device.rack_position || ''].filter(Boolean).join(' · ')"
            disabled
            class="w-full"
          />
        </template>
        <template v-else>
          <label for="device-cluster" class="font-bold whitespace-nowrap">Cluster</label>
          <UInput
            v-if="deviceForm"
            id="device-cluster"
            v-model="createForm.cluster_name"
            class="w-full"
          />
          <UInput
            v-else
            id="device-cluster"
            :model-value="device.cluster_name || ''"
            disabled
            class="w-full"
          />
          <label for="device-cluster-type" class="font-bold whitespace-nowrap">Cluster type</label>
          <UInput
            v-if="deviceForm"
            id="device-cluster-type"
            v-model="createForm.cluster_type"
            class="w-full"
          />
          <UInput
            v-else
            id="device-cluster-type"
            :model-value="device.cluster_type || ''"
            disabled
            class="w-full"
          />
          <label for="device-cluster-group" class="font-bold whitespace-nowrap">Cluster group</label>
          <UInput
            v-if="deviceForm"
            id="device-cluster-group"
            v-model="createForm.cluster_group"
            class="w-full"
          />
          <UInput
            v-else
            id="device-cluster-group"
            :model-value="device.cluster_group || ''"
            disabled
            class="w-full"
          />
          <label for="device-host" class="font-bold whitespace-nowrap">Host</label>
          <USelect
            v-if="deviceForm"
            id="device-host"
            v-model="createForm.host_device_id"
            :items="hostItems"
            class="w-full"
          />
          <UInput
            v-else
            id="device-host"
            :model-value="device.host_name || ''"
            disabled
            class="w-full"
          />
        </template>

        <label for="device-comments" class="font-bold whitespace-nowrap self-start mt-2"
          >Comments</label
        >
        <UTextarea
          v-if="deviceForm"
          id="device-comments"
          v-model="createForm.comments"
          :rows="2"
          class="w-full"
        />
        <UTextarea
          v-else
          id="device-comments"
          :model-value="device.comments || ''"
          disabled
          :rows="2"
          class="w-full"
        />

        <span class="font-bold whitespace-nowrap self-start mt-1">Images</span>
        <div class="flex flex-col gap-2">
          <div v-if="deviceTypeImages.front || deviceTypeImages.rear" class="flex flex-wrap gap-3">
            <img
              v-if="deviceTypeImages.front"
              :src="deviceTypeImages.front"
              alt="Device type front"
              class="max-h-32 rounded border border-default"
            />
            <img
              v-if="deviceTypeImages.rear"
              :src="deviceTypeImages.rear"
              alt="Device type rear"
              class="max-h-32 rounded border border-default"
            />
          </div>
          <div v-if="attachments.length" class="flex flex-wrap gap-3">
            <a
              v-for="img in attachments"
              :key="img.id"
              :href="mediaSrc(img.image_url)"
              target="_blank"
              rel="noreferrer"
            >
              <img
                :src="mediaSrc(img.image_url)"
                :alt="img.name || 'Attachment'"
                class="max-h-32 rounded border border-default"
              />
            </a>
          </div>
          <span v-if="!deviceTypeImages.front && !deviceTypeImages.rear && !attachments.length" class="text-sm text-muted"
            >No images</span
          >
        </div>

        <span class="font-bold whitespace-nowrap self-start mt-1">Journal</span>
        <div class="flex flex-col gap-2">
          <div v-for="entry in journals" :key="entry.id" class="rounded border border-default p-2 text-sm">
            <div class="flex items-center justify-between gap-2">
              <span class="text-muted">{{ entry.kind }} · {{ entry.created_by || '—' }}</span>
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-trash"
                color="error"
                variant="ghost"
                size="xs"
                @click="removeJournal(entry)"
              />
            </div>
            <div class="whitespace-pre-wrap">{{ entry.comments }}</div>
          </div>
          <div v-if="authStore.canWrite" class="flex gap-2">
            <UTextarea v-model="journalDraft" :rows="2" class="w-full" />
            <UButton label="Add" size="sm" :loading="journalSaving" @click="addJournal" />
          </div>
        </div>

        <span class="font-bold whitespace-nowrap self-start mt-1">Monitoring</span>
        <div class="flex flex-col gap-2">
          <label class="flex items-center gap-2">
            <USwitch v-if="deviceForm" v-model="createForm.cf_monitor_icinga" />
            <USwitch v-else :model-value="!!device.cf_monitor_icinga" disabled />
            <span>Icinga</span>
          </label>
          <label class="flex items-center gap-2">
            <USwitch v-if="deviceForm" v-model="createForm.cf_monitor_librenms" />
            <USwitch v-else :model-value="!!device.cf_monitor_librenms" disabled />
            <span>LibreNMS</span>
          </label>
          <label class="flex items-center gap-2">
            <USwitch v-if="deviceForm" v-model="createForm.cf_monitor_grafana" />
            <USwitch v-else :model-value="!!device.cf_monitor_grafana" disabled />
            <span>Grafana</span>
          </label>
          <label class="flex items-center gap-2">
            <USwitch v-if="deviceForm" v-model="createForm.cf_backup_oxidized" />
            <USwitch v-else :model-value="!!device.cf_backup_oxidized" disabled />
            <span>Oxidized backup</span>
          </label>
          <label class="flex items-center gap-2">
            <USwitch v-if="deviceForm" v-model="createForm.cf_alarm_interfaces" />
            <USwitch v-else :model-value="!!device.cf_alarm_interfaces" disabled />
            <span>Interface alarms</span>
          </label>
        </div>

        <label for="device-alarm-timeperiod" class="font-bold whitespace-nowrap">Alarm timeperiod</label>
        <UInput
          v-if="deviceForm"
          id="device-alarm-timeperiod"
          v-model="createForm.cf_alarm_timeperiod"
          class="w-full"
        />
        <UInput
          v-else
          id="device-alarm-timeperiod"
          :model-value="device.cf_alarm_timeperiod || ''"
          disabled
          class="w-full"
        />

        <label for="device-alarm-destination" class="font-bold whitespace-nowrap">Alarm destination</label>
        <UInput
          v-if="deviceForm"
          id="device-alarm-destination"
          v-model="createForm.cf_alarm_destination"
          class="w-full"
        />
        <UInput
          v-else
          id="device-alarm-destination"
          :model-value="device.cf_alarm_destination || ''"
          disabled
          class="w-full"
        />

        <label for="device-snmp" class="font-bold whitespace-nowrap">SNMP community</label>
        <UInput
          v-if="deviceForm"
          id="device-snmp"
          v-model="createForm.snmp_community"
          class="w-full"
        />
        <UInput
          v-else
          id="device-snmp"
          :model-value="device.snmp_community || ''"
          disabled
          class="w-full"
        />

        <label for="device-netconf" class="font-bold whitespace-nowrap">NETCONF port</label>
        <UInput
          v-if="deviceForm"
          id="device-netconf"
          v-model.number="createForm.netconf_port"
          type="number"
          class="w-full"
        />
        <UInput
          v-else
          id="device-netconf"
          :model-value="device.netconf_port || 0"
          disabled
          class="w-full"
        />

        <label for="device-config-context" class="font-bold whitespace-nowrap self-start mt-1">Config context</label>
        <UTextarea
          v-if="deviceForm"
          id="device-config-context"
          v-model="createForm.config_context"
          :rows="4"
          class="w-full font-mono"
        />
        <UTextarea
          v-else
          id="device-config-context"
          :model-value="configContextText(device.config_context)"
          disabled
          :rows="4"
          class="w-full font-mono"
        />
      </div>
    </template>

    <template #interfaces>
      <div class="flex flex-col h-full min-h-0">
        <div class="flex flex-wrap items-end gap-2 mb-4 shrink-0">
          <UButton
            v-if="deviceForm && authStore.canWrite"
            label="New"
            icon="i-lucide-plus"
            size="sm"
            color="neutral"
            @click="openNewIface"
          />
          <UButton
            label="Refresh"
            icon="i-lucide-refresh-cw"
            size="sm"
            variant="outline"
            color="neutral"
            :loading="refreshingInterfaces"
            :disabled="!canUseDriver"
            @click="refreshInterfaces"
          />
          <UButton
            label="Save changes"
            icon="i-lucide-save"
            size="sm"
            :loading="updatingInterfaces"
            :disabled="!canUseDriver"
            @click="updateInterfaces"
          />
          <SearchInput v-model="ifaceSearch" size="sm" class="w-56" />
          <span v-if="!isSupportedDriverPlatform" class="text-sm text-muted-color"
            >Refresh/Update require an EOS, SROS-MD, IOS-XR, VRP or CISCOSMB device (this device is
            "{{ device?.platform || 'unknown' }}").</span
          >
        </div>

        <UTable
          v-model:sorting="interfaceSorting"
          :data="filteredIfaces"
          :columns="interfaceColumns"
          :empty="ifaceEmpty"
          sticky
          class="flex-1 min-h-0 overflow-y-auto"
        >
          <template #name-header="{ column }">
            <SortableColumnHeader :column="column" label="Name" />
          </template>
          <template #description-header="{ column }">
            <SortableColumnHeader :column="column" label="Description" />
          </template>
          <template #vrf-header="{ column }">
            <SortableColumnHeader :column="column" label="VRF" />
          </template>
          <template #vrf-cell="{ row }">
            {{ row.original.vrf || '—' }}
          </template>

          <template #actions-cell="{ row }">
            <UButton
              icon="i-lucide-pencil"
              variant="outline"
              size="sm"
              title="Edit interface"
              @click="openEditIface(row.original)"
            />
          </template>
          <template #name-cell="{ row }">
            <span class="whitespace-nowrap">{{ row.original.name }}</span>
          </template>
          <template #type-cell="{ row }">
            <span class="whitespace-nowrap">{{ typeLabel(row.original.type) }}</span>
          </template>
          <template #description-cell="{ row }">
            <div class="flex items-center gap-1">
              <UInput
                v-model="row.original.description"
                :disabled="!authStore.canWrite"
                size="sm"
                class="w-full min-w-lg"
              />
              <span
                v-if="isDescriptionChanged(row.original)"
                title="Changed, not yet saved"
                class="size-1.5 rounded-full bg-warning shrink-0"
              />
            </div>
          </template>
          <template #vlans-cell="{ row }">
            <span
              class="whitespace-nowrap text-sm"
              :title="vlanSummary(row.original).title || undefined"
              >{{ vlanSummary(row.original).text || '—' }}</span
            >
          </template>
          <template #optical-cell="{ row }">
            <div class="flex items-center gap-1">
              <USelect
                v-if="authStore.opticalEnabled && authStore.canWrite"
                :model-value="row.original.optical?.role || ''"
                :items="opticalRoles"
                value-key="value"
                label-key="label"
                class="w-36"
                @update:model-value="savePortRole(row.original, $event)"
              />
              <span v-else>{{ row.original.optical?.role || '—' }}</span>
              <UInput
                v-if="
                  row.original.optical?.role === 'roadm_adddrop' ||
                  row.original.optical?.role === 'txp_line'
                "
                class="w-24"
                placeholder="THz"
                :model-value="
                  row.original.optical?.freq_hz
                    ? (row.original.optical.freq_hz / 1e12).toFixed(4)
                    : ''
                "
                @change="
                  (e) =>
                    putOpticalPort(row.original.id, {
                      role: row.original.optical.role,
                      freq_thz: Number(e.target.value),
                    }).then((p) => {
                      row.original.optical = p
                    })
                "
              />
            </div>
          </template>
          <template #services-cell="{ row }">
            <div class="flex flex-wrap gap-1">
              <UButton
                v-for="svc in row.original.services ?? []"
                :key="svc.id"
                :label="svc.service_id || 'Service'"
                icon="i-lucide-link"
                size="sm"
                variant="outline"
                color="neutral"
                @click="openService(svc.id)"
              />
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-plus"
                size="sm"
                variant="ghost"
                color="neutral"
                title="Add service"
                @click="openAttach(row.original)"
              />
            </div>
          </template>
          <template #addresses-cell="{ row }">
            <div class="flex flex-wrap items-center gap-1">
              <span
                v-for="addr in row.original.addresses ?? []"
                :key="addr.id"
                class="inline-flex items-center gap-0.5 whitespace-nowrap text-sm"
              >
                <span>{{ addr.address }}</span>
                <UBadge v-if="isManagementAddr(addr)" color="info" variant="subtle" size="xs">
                  mgmt
                </UBadge>
                <UButton
                  v-if="authStore.canWrite"
                  icon="i-lucide-pencil"
                  size="xs"
                  variant="outline"
                  title="Edit address"
                  @click="openEditAddr(row.original, addr)"
                />
              </span>
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-plus"
                size="xs"
                variant="ghost"
                color="neutral"
                title="Add IP address"
                @click="openAddAddr(row.original)"
              />
            </div>
          </template>
        </UTable>
        <div v-if="authStore.opticalEnabled && isOpticalDevice" class="mt-4 shrink-0">
          <div class="font-bold mb-2">Cross-connects</div>
          <ul v-if="xconnects.length" class="mb-2">
            <li v-for="x in xconnects" :key="x.id" class="flex items-center gap-2">
              <span>
                {{ xcKindLabels[x.kind] || x.kind }} · {{ interfaceNameById(x.interface_a_id) }} ↔
                {{ interfaceNameById(x.interface_b_id) }}
              </span>
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-trash"
                size="xs"
                variant="ghost"
                color="error"
                @click="removeXConnect(x)"
              />
            </li>
          </ul>
          <p v-else class="text-sm text-muted-color mb-2">No cross-connects on this device.</p>
          <div v-if="authStore.canWrite" class="flex flex-wrap gap-2 mt-2 items-center">
            <USelectMenu
              v-model="xcKind"
              :items="xcKindItems"
              value-key="value"
              label-key="label"
              class="w-48"
            />
            <USelectMenu
              v-model="xcA"
              :items="xcInterfaceItems"
              value-key="value"
              label-key="label"
              placeholder="Port A"
              class="min-w-64 w-72"
            />
            <USelectMenu
              v-model="xcB"
              :items="xcInterfaceItems"
              value-key="value"
              label-key="label"
              placeholder="Port B"
              class="min-w-64 w-72"
            />
            <UButton label="Add" :disabled="!xcA || !xcB" @click="addXConnect" />
          </div>
        </div>
      </div>
    </template>

    <template #vlans>
      <div class="flex flex-col h-full min-h-0">
        <p v-if="!isGlobalVlanPlatform" class="text-sm text-muted-color mb-3 shrink-0">
          VLAN assignment can be pushed on EOS, VRP and CISCOSMB devices (this device is "{{
            device?.platform || 'unknown'
          }}").
        </p>
        <VlanEditDialog
          ref="vlanEditor"
          :interfaces="device?.interfaces ?? []"
          :device-id="device?.id"
          :device-name="device?.name"
          :platform="device?.platform"
          :can-save="authStore.canWrite && isGlobalVlanPlatform"
          @saved="onVlanSaved"
        />
      </div>
    </template>

    <template #oxidized>
      <div class="h-full min-h-0">
        <OxidizedNodePanel v-if="detailTab === 'oxidized'" :node-name="device.name" />
      </div>
    </template>

    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="deviceForm && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deletingDevice"
          @click="removeLocalDevice"
        />
        <UButton label="Close" icon="i-lucide-x" variant="ghost" class="ms-auto" @click="close" />
        <UButton
          v-if="deviceForm && authStore.canWrite"
          label="Save"
          icon="i-lucide-check"
          :loading="createSaving"
          @click="saveLocalDevice"
        />
      </div>
    </template>
  </DcimDetailDialog>

  <InterfaceEditorDialog
    v-model:open="ifaceFormOpen"
    v-model:form="ifaceForm"
    :title="ifaceDialogTitle"
    kind="device"
    :writable="ifaceFormWritable"
    :saving="ifaceSaving"
    :editing="!!ifaceEditingId"
    :can-write="authStore.canWrite"
    :can-delete="!!ifaceEditingId && authStore.canWrite && ifaceFormWritable"
    :deleting="ifaceDeleting"
    @save="saveIface"
    @delete="removeIface"
  />

  <FormModal v-model:open="addrFormOpen" :source="addrForm" :title="addrDialogTitle">
    <template #body>
      <div class="flex flex-col gap-4">
        <UCheckbox
          v-if="authStore.netboxEnabled || addrForm.netbox"
          v-model="addrForm.netbox"
          :disabled="!!addrForm.netbox_id"
          label="Also create in NetBox"
        />
        <UFormField label="Address">
          <div class="flex gap-2">
            <UInput
              v-model="addrForm.address"
              class="w-full font-mono"
              placeholder="10.0.0.1/24"
              autofocus
            />
            <UButton
              v-if="authStore.ipamEnabled"
              label="Pick"
              icon="i-lucide-layout-grid"
              color="neutral"
              variant="outline"
              @click="addrPickerOpen = true"
            />
          </div>
        </UFormField>
        <UFormField label="DNS name">
          <UInput v-model="addrForm.dns_name" class="w-full" />
        </UFormField>
        <UFormField label="VRF">
          <UInput v-model="addrForm.vrf" class="w-full" />
        </UFormField>
        <UFormField label="Role">
          <UInput v-model="addrForm.role" class="w-full" />
        </UFormField>
        <UCheckbox v-model="addrForm.management" label="Management IP address" />
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="addrEditingId && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="addrDeleting"
          @click="removeEditingAddr"
        />
        <UButton label="Cancel" icon="i-lucide-x" variant="ghost" class="ms-auto" @click="close" />
        <UButton
          :label="addrEditingId ? 'Save' : 'Add'"
          icon="i-lucide-check"
          :loading="addrSaving"
          @click="saveNewAddr"
        />
      </div>
    </template>
  </FormModal>

  <IpamAddressPicker v-model:open="addrPickerOpen" @select="onPickAddr" />

  <UModal
    v-model:open="primaryWarnOpen"
    title="No primary IP address"
    :dismissible="false"
    :ui="{ overlay: 'z-[70]', content: 'z-[70]' }"
  >
    <template #body>
      <p class="text-sm">
        This device has no primary IP address. Continue without one, or go back and mark this
        address as the management IP.
      </p>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton
          label="Go back"
          color="neutral"
          variant="outline"
          @click="primaryWarnOpen = false"
        />
        <UButton label="Continue" @click="continueWithoutPrimary" />
      </div>
    </template>
  </UModal>

  <ServiceEditDialog
    v-model:open="serviceDialogOpen"
    :service-id="editingServiceId"
    @saved="reloadDeviceInterfaces"
    @deleted="reloadDeviceInterfaces"
  />

  <AttachServiceDialog
    v-model:open="attachOpen"
    :device-id="attachTarget?.deviceId"
    :device-name="attachTarget?.deviceName"
    :interface-id="attachTarget?.interfaceId"
    :interface-name="attachTarget?.interfaceName"
    @attached="reloadDeviceInterfaces"
  />

  <SiteSelector
    v-model:visible="siteSelectorVisible"
    :selected-name="createForm.site"
    @select="onSiteSelected"
  />
</template>
