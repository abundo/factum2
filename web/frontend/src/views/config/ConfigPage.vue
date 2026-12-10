<script setup>
import { useToast } from '@nuxt/ui/composables'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  createMacro,
  createScope,
  createServiceType,
  createVariable,
  deleteAssignment,
  deleteMacro,
  deleteScope,
  deleteServiceType,
  deleteVariable,
  detachScope,
  moveScope,
  getMatrix,
  listAssignments,
  listScopes,
  listMacros,
  listServiceTypes,
  listVariables,
  putConnectionTypeImage,
  renderConfig,
  resolveInterface,
  updateMacro,
  updateScope,
  updateServiceType as updateCatalogServiceType,
  updateVariable,
  upsertAssignment,
} from '@/api/config'
import { getCustomers } from '@/api/customers'
import { getDevices } from '@/api/devices'
import {
  deleteService,
  getServiceEndpoints,
  getServices,
  putServiceEndpoints,
  updateServiceType as updateServiceRowType,
} from '@/api/services'
import ConfigBundleDialog from '@/components/ConfigBundleDialog.vue'
import InfoPopover from '@/components/InfoPopover.vue'
import DeviceCreateWizard from '@/components/DeviceCreateWizard.vue'
import DeviceDetailDialog from '@/components/DeviceDetailDialog.vue'
import ConfigNodeInspector from '@/components/ConfigNodeInspector.vue'
import ConfigScopeTree from '@/components/ConfigScopeTree.vue'
import GoTemplateEditor from '@/components/GoTemplateEditor.vue'
import SearchInput from '@/components/SearchInput.vue'
import ServiceTypeFieldEditor from '@/components/ServiceTypeFieldEditor.vue'
import ServiceInstanceForm from '@/components/ServiceInstanceForm.vue'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import { useSearch, valuesText } from '@/utils/search'
import { cfgmgmtMacroSchema, withCfgmgmtContext } from '@/utils/goTemplateSchemas'
import {
  applySchemaDefaults,
  endpointsReady,
  findServiceScope,
  schemaMissingRequired,
  swallowAttachConflict,
} from '@/utils/serviceEndpoints'

defineOptions({ name: 'ConfigPage' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete, ask } = useConfirm()
const treeRef = ref(null)
const deviceDetailOpen = ref(false)
const deviceDetailId = ref(0)
const createDeviceOpen = ref(false)
const createDeviceParentId = ref(null)
const createDeviceSiteId = ref(0)
const filter = ref('')
const saving = ref(false)
const tab = ref('tree')
const catalogOpen = ref(false)
const bundleOpen = ref(false)
const bundleMode = ref('export')
const catalogTab = ref('types')
const catalogCLI = ref(null)
const catalogAssignments = ref([])
const selected = ref(null)
const reloadKey = ref(0)

const menu = ref({ open: false, x: 0, y: 0, node: null })
const dialog = ref(null)
const form = ref({})
const formError = ref('')
const confirm = ref(null)
const attachDeviceId = ref(null)
const attachServiceId = ref(null)
const devices = ref([])
const customers = ref([])
const attachableServices = ref([])
const draftEndpoint = ref(null)
const scopesById = ref({})
const createStep = ref('pick')
const createDefinition = ref(null)
const createFields = ref({})
const createConnectionTypeId = ref(null)
const createEndpoints = ref([])
const createSubmitted = ref(false)
const createResult = ref(null)

const assignments = ref([])
const variables = ref([])
const resolved = ref([])
const matrixVar = ref(null)
const matrixRows = ref([])
const serviceTypes = ref([])
const macros = ref([])
const {
  search: variableSearch,
  words: variableWords,
  filtered: filteredVariables,
} = useSearch(variables, (row) =>
  valuesText(
    row.name,
    row.type,
    row.required ? 'yes' : '',
    row.secret ? 'yes' : '',
    row.description,
  ),
)
const variableEmpty = computed(() =>
  variableWords.value.length && variables.value.length
    ? 'Nothing matches the search.'
    : 'No variables.',
)
const {
  search: typeSearch,
  words: typeWords,
  filtered: filteredTypes,
} = useSearch(serviceTypes, (row) =>
  valuesText(row.name, row.description, row.sync_source, row.netbox_type),
)
const typeEmpty = computed(() =>
  typeWords.value.length && serviceTypes.value.length
    ? 'Nothing matches the search.'
    : 'No service definitions.',
)
const {
  search: macroSearch,
  words: macroWords,
  filtered: filteredMacros,
} = useSearch(macros, (row) => valuesText(row.name))
const macroEmpty = computed(() =>
  macroWords.value.length && macros.value.length ? 'Nothing matches the search.' : 'No macros.',
)
function catalogCLITypeName(scope) {
  if (scope.service_type_id) {
    return serviceTypes.value.find((t) => t.id === scope.service_type_id)?.name ?? ''
  }
  const parent = scopesById.value[scope.parent_id]
  const grand = parent ? scopesById.value[parent.parent_id] : null
  const catalog = grand ? scopesById.value[grand.parent_id] : null
  if (
    parent?.kind === 'folder' &&
    grand?.kind === 'folder' &&
    grand.name === 'peering' &&
    catalog?.name === '_catalog'
  ) {
    return parent.name
  }
  return ''
}
const catalogCLIs = computed(() =>
  Object.values(scopesById.value)
    .filter((s) => s.kind === 'cli' && (s.service_type_id || catalogCLITypeName(s)))
    .map((s) => ({
      ...s,
      type_name: catalogCLITypeName(s),
    }))
    .sort((a, b) =>
      `${a.type_name}\0${a.platform}\0${a.name}`.localeCompare(
        `${b.type_name}\0${b.platform}\0${b.name}`,
      ),
    ),
)
const {
  search: cliSearch,
  words: cliWords,
  filtered: filteredCLIs,
} = useSearch(catalogCLIs, (row) =>
  valuesText(row.name, row.platform, row.type_name, row.payload_kind),
)
const cliEmpty = computed(() =>
  cliWords.value.length && catalogCLIs.value.length
    ? 'Nothing matches the search.'
    : 'No CLI objects.',
)
const {
  search: matrixSearch,
  words: matrixWords,
  filtered: filteredMatrix,
} = useSearch(matrixRows, (row) =>
  valuesText(row.device_name, row.interface_name, row.error, row.value, row.source_name),
)
const matrixEmpty = computed(() =>
  matrixWords.value.length && matrixRows.value.length ? 'Nothing matches the search.' : 'No rows.',
)
const previewDeviceId = ref(null)
const preview = ref(null)
const previewOpen = ref(false)
const previewLoading = ref(false)
const TREE_WIDTH_KEY = 'factum:config-tree-width'
const TREE_WIDTH_DEFAULT = 360
const TREE_WIDTH_MIN = 220
function loadTreeWidth() {
  const n = Number(localStorage.getItem(TREE_WIDTH_KEY))
  return Number.isFinite(n) && n >= TREE_WIDTH_MIN ? n : TREE_WIDTH_DEFAULT
}
const treeWidth = ref(loadTreeWidth())
const treeResizing = ref(false)
const macroBodyPlaceholder = 'Jet template. Inserted with {{ include "name" }}.'

const tabItems = [
  {
    label: 'Tree',
    value: 'tree',
    slot: 'tree',
    class: 'flex min-h-0 h-full flex-1 flex-col overflow-auto lg:overflow-hidden',
  },
  { label: 'Matrix', value: 'matrix', slot: 'matrix' },
]
const catalogTabItems = [
  { label: 'Variables', value: 'variables', slot: 'variables' },
  { label: 'Service definitions', value: 'types', slot: 'types' },
  { label: 'CLI objects', value: 'cli', slot: 'cli' },
  { label: 'Macros', value: 'macros', slot: 'macros' },
]

const varTypeOptions = [
  { label: 'string', value: 'string' },
  { label: 'int', value: 'int' },
  { label: 'bool', value: 'bool' },
  { label: 'enum', value: 'enum' },
  { label: 'ip', value: 'ip' },
  { label: 'prefix', value: 'prefix' },
  { label: 'vlan', value: 'vlan' },
  { label: 'interface_ref', value: 'interface_ref' },
  { label: 'secret', value: 'secret' },
  { label: 'list (array)', value: 'list' },
  { label: 'map (hash)', value: 'map' },
]

const platformOptions = [
  { label: 'eos', value: 'eos' },
  { label: 'ios-xr', value: 'ios-xr' },
  { label: 'sros', value: 'sros' },
  { label: 'sros-md', value: 'sros-md' },
  { label: 'vrp', value: 'vrp' },
]

const syncSourceOptions = [
  { label: '(none)', value: '' },
  { label: 'eline — DeviceConfig.ELINEs', value: 'eline' },
  { label: 'elan — DeviceConfig.ELANs', value: 'elan' },
  { label: 'l3vpn — DeviceConfig.L3VPNs', value: 'l3vpn' },
]
const netboxTypeOptions = [
  { label: '(none)', value: '' },
  { label: 'evpl — L2VPN point to point', value: 'evpl' },
  { label: 'vpls — L2VPN multipoint', value: 'vpls' },
  { label: 'vrf — IPAM VRF', value: 'vrf' },
]

const deviceOptions = computed(() => devices.value.map((d) => ({ label: d.name, value: d.id })))
const customerOptions = computed(() => customers.value.map((c) => ({ label: c.name, value: c.id })))
const attachServiceOptions = computed(() =>
  attachableServices.value.map((s) => ({
    label: `${s.service_id} (${s.service_type || 'typed'})`,
    value: s.id,
  })),
)
const varOptions = computed(() => variables.value.map((v) => ({ label: v.name, value: v.name })))
const categoryOptions = [
  { label: 'CN', value: 'CN' },
  { label: 'CI', value: 'CI' },
]
const orgKindTitles = { folder: 'Folder', region: 'Region', site: 'Site', location: 'Location' }

const macroSchema = computed(() =>
  withCfgmgmtContext(cfgmgmtMacroSchema, {
    macros: macros.value,
    variables: variables.value,
  }),
)
const assignDef = computed(() => {
  const id = optionValue(form.value?.variable_def_id)
  return variables.value.find((v) => v.id === id) ?? null
})
const assignEnumOptions = computed(() => {
  const en = assignDef.value?.constraints?.enum
  if (!Array.isArray(en)) return []
  return en.map((v) => ({ label: String(v), value: v }))
})
const matrixStart = computed(() => nearestMatrixNode(selected.value) || selected.value)

const constraintsPlaceholder = computed(() => {
  switch (optionValue(form.value?.type)) {
    case 'list':
      return '{"items":{"type":"ip"}}'
    case 'map':
      return '{"keys":{"type":"string"},"values":{"type":"int"}}'
    case 'enum':
      return '{"enum":["a","b"]}'
    case 'int':
      return '{"min":0,"max":100}'
    case 'string':
      return '{"regex":"^\\\\S+$"}'
    default:
      return '{"enum":["a","b"]}'
  }
})

const constraintsHint = computed(() => {
  switch (optionValue(form.value?.type)) {
    case 'list':
      return 'Type list entries with items. Shorthand {"items":"ip"} or {"items":{"type":"int","min":1}}. min/max are list length.'
    case 'map':
      return 'Type map keys and values with keys and values. Example {"keys":"string","values":{"type":"int"}}. JSON keys are strings; keys may be string, int, enum, ip, prefix, vlan. min/max are size.'
    case 'enum':
      return 'Allowed values: {"enum":["a","b"]}.'
    default:
      return 'Optional. Enum, min, max, regex depending on type.'
  }
})

function errMsg(err, fallback) {
  return err.response?.data?.error ?? err.message ?? fallback
}

function applyFilter(q) {
  treeRef.value?.filter(q)
}

function isOrgKind(kind) {
  return kind === 'folder' || kind === 'region' || kind === 'site' || kind === 'location'
}

function isReservedFolder(node) {
  if (!node || node.kind !== 'folder') return false
  if (node.title === 'global' && !node.parent_id) return true
  return node.title === '_catalog' || node.title === '_services'
}

function canRename(node) {
  if (!node?.id) return false
  if (isReservedFolder(node)) return false
  if (node.kind === 'parameter' && node.title === 'parameters') return false
  return (
    isOrgKind(node.kind) ||
    node.kind === 'parameter' ||
    node.kind === 'cli' ||
    node.kind === 'resource'
  )
}

const renameKindLabels = {
  folder: 'folder',
  region: 'region',
  site: 'site',
  location: 'location',
  parameter: 'parameter object',
  cli: 'CLI object',
  resource: 'resource',
}

function canAddParameter(kind) {
  return isOrgKind(kind) || kind === 'device' || kind === 'interface' || kind === 'service'
}

function canAddResource(kind) {
  return isOrgKind(kind) || kind === 'device' || kind === 'interface'
}

function itemsFor(node) {
  const write = authStore.canWrite
  if (!write) {
    return node
      ? [
          { id: 'expand', label: 'Expand' },
          { id: 'collapse', label: 'Collapse' },
        ]
      : []
  }
  if (!node) {
    return [{ id: 'add-folder', label: 'Add folder' }]
  }
  const items = [
    { id: 'expand', label: 'Expand' },
    { id: 'collapse', label: 'Collapse' },
  ]
  if (canRename(node)) {
    items.push({ id: 'rename', label: 'Rename' })
  }
  if (isOrgKind(node.kind)) {
    items.push({ id: 'sep' }, { id: 'add-folder', label: 'Add child folder' })
    items.push({ id: 'add-site', label: 'Add site' })
    items.push({ id: 'add-location', label: 'Add location' })
    items.push({ id: 'create-device', label: 'Create device' })
    items.push({ id: 'attach-device', label: 'Attach device' })
    items.push({ id: 'add-parameter', label: 'Add parameter object' })
    items.push({ id: 'add-resource', label: 'Add resource' })
    items.push({ id: 'add-cli', label: 'Add CLI object' })
    items.push({ id: 'create-service', label: 'Create service' })
    items.push({ id: 'attach-service', label: 'Attach existing service' })
  }
  if (node.kind === 'device' || node.kind === 'interface') {
    items.push({ id: 'sep-cli' }, { id: 'add-parameter', label: 'Add parameter object' })
    items.push({ id: 'add-resource', label: 'Add resource' })
    items.push({ id: 'add-cli', label: 'Add CLI object' })
    items.push({ id: 'create-service', label: 'Create service' })
  }
  if (node.kind === 'service') {
    items.push({ id: 'sep-param' }, { id: 'add-parameter', label: 'Add parameter object' })
  }
  if (node.kind === 'device') {
    items.push({ id: 'attach-service', label: 'Attach existing service' })
    items.push({ id: 'sep2' }, { id: 'detach', label: 'Detach', danger: true })
  } else if (node.kind === 'service_ref') {
    items.push({ id: 'sep-ref' }, { id: 'open-service', label: 'Open service' })
    items.push({ id: 'remove-endpoint', label: 'Remove endpoint', danger: true })
  } else if (node.kind === 'service') {
    items.push({ id: 'sep2' }, { id: 'del', label: 'Detach from tree', danger: true })
    items.push({ id: 'delete-service', label: 'Delete service', danger: true })
  } else if (
    node.kind !== 'interface' &&
    node.kind !== 'service_endpoint' &&
    !isReservedFolder(node)
  ) {
    items.push({ id: 'sep2' }, { id: 'del', label: 'Delete', danger: true })
  }
  return items
}

const menuItems = computed(() => itemsFor(menu.value.node))

function onContextMenu({ x, y, node }) {
  menu.value = { open: true, x, y, node }
}

function closeMenu() {
  menu.value = { ...menu.value, open: false }
}

function isLeafKind(kind) {
  return (
    kind === 'parameter' ||
    kind === 'cli' ||
    kind === 'resource' ||
    kind === 'service' ||
    kind === 'service_endpoint' ||
    kind === 'service_ref'
  )
}

function servicesFolderId() {
  const rows = Object.values(scopesById.value)
  const root = rows.find((s) => s.kind === 'folder' && s.name === 'global' && !s.parent_id)
  if (!root) return null
  const folder = rows.find(
    (s) => s.kind === 'folder' && s.name === '_services' && s.parent_id === root.id,
  )
  return folder?.id ?? null
}

function serviceParentId(node) {
  if (!node) return servicesFolderId()
  if (isOrgKind(node.kind)) return node.id
  if (node.kind === 'device') {
    const p = scopesById.value[node.parent_id]
    if (p && isOrgKind(p.kind)) return p.id
    return servicesFolderId()
  }
  if (node.kind === 'interface') {
    return serviceParentId(scopesById.value[node.parent_id])
  }
  return servicesFolderId()
}

function emptyEndpoint(extra = {}) {
  return {
    role: 'interface',
    device_id: extra.device_id ?? null,
    interface_id: extra.interface_id ?? null,
    fields: { ...extra.fields },
    label: extra.label ?? '',
  }
}

function seedCreateEndpoints(def, fromIface) {
  const n = def?.interfaces?.min || 0
  const ifaceFields = applySchemaDefaults(def?.interfaces?.fields)
  const list = []
  for (let i = 0; i < n; i++) list.push(emptyEndpoint({ fields: ifaceFields }))
  if (fromIface?.device_id && fromIface?.interface_id) {
    const slot = {
      role: 'interface',
      device_id: fromIface.device_id,
      interface_id: fromIface.interface_id,
      fields: { ...ifaceFields },
      label: fromIface.title || '',
    }
    if (list.length) list[0] = { ...list[0], ...slot }
    else list.push(slot)
  }
  createEndpoints.value = list
}

function pickCreateDefinition(t) {
  createDefinition.value = t
  createFields.value = applySchemaDefaults(t.schema)
  createConnectionTypeId.value = t.connection_types?.[0]?.id ?? null
  seedCreateEndpoints(t, form.value.from_interface)
  createStep.value = 'form'
}

function openCreateService(node) {
  form.value = {
    parent_id: serviceParentId(node),
    category: 'CN',
    company: null,
    from_interface: node?.kind === 'interface' ? node : null,
  }
  createStep.value = 'pick'
  createDefinition.value = null
  createFields.value = {}
  createConnectionTypeId.value = null
  createEndpoints.value = []
  createSubmitted.value = false
  createResult.value = null
  if (!customers.value.length) {
    getCustomers()
      .then((rows) => {
        customers.value = rows ?? []
      })
      .catch(() => {
        customers.value = []
      })
  }
  dialog.value = 'create-service'
}

function fieldServiceId(fields) {
  const v = fields?.service_id
  const n = Number(v)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function createEndpointsBody() {
  return createEndpoints.value.map((ep) => ({
    role: 'interface',
    device_id: ep.device_id,
    interface_id: ep.interface_id,
    fields: ep.fields || {},
  }))
}

function selectCreatedNode(node) {
  if (form.value.from_interface?.device_id && form.value.from_interface?.interface_id) {
    draftEndpoint.value = {
      role: 'interface',
      device_id: form.value.from_interface.device_id,
      interface_id: form.value.from_interface.interface_id,
      fields: {},
      service_id: node.service_id,
    }
  }
  selected.value = {
    key: String(node.id),
    id: node.id,
    title: node.name,
    kind: 'service',
    service_id: node.service_id,
  }
}

function nearestMatrixNode(node) {
  if (!node) return null
  if (!isLeafKind(node.kind)) return node
  let cur = node
  const map = scopesById.value
  while (cur) {
    if (
      cur.kind === 'folder' ||
      cur.kind === 'region' ||
      cur.kind === 'site' ||
      cur.kind === 'location' ||
      cur.kind === 'device'
    ) {
      return cur
    }
    if (!cur.parent_id) return null
    cur = map[cur.parent_id]
  }
  return null
}

function onTreeDblClick(node) {
  if (node?.kind !== 'device' || !node.device_id) return
  deviceDetailId.value = node.device_id
  deviceDetailOpen.value = true
}

function onDeviceDetailChanged() {
  reloadKey.value += 1
}

function onSelect(node) {
  selected.value = node
  if (node?.id) loadNodeDetails(node)
  if (node?.kind === 'device' && node.device_id) {
    previewDeviceId.value = node.device_id
  } else if (isLeafKind(node?.kind)) {
    const anc = nearestMatrixNode(node)
    if (anc?.kind === 'device' && anc.device_id) {
      previewDeviceId.value = anc.device_id
    }
  }
}

async function loadNodeDetails(node) {
  try {
    assignments.value = await listAssignments(node.id)
  } catch {
    assignments.value = []
  }
  resolved.value = []
  if (node.kind === 'interface' && node.interface_id) {
    try {
      resolved.value = await resolveInterface(node.interface_id)
    } catch {
      resolved.value = []
    }
  }
}

async function runMenu(id) {
  const node = menu.value.node
  closeMenu()
  if (id === 'expand') {
    treeRef.value?.expandNode(node?.key)
    return
  }
  if (id === 'collapse') {
    treeRef.value?.collapseNode(node?.key)
    return
  }
  if (id === 'rename' && node?.id) {
    form.value = { id: node.id, name: node.title, kind: node.kind }
    dialog.value = 'rename'
    return
  }
  if (id === 'add-folder' || id === 'add-site' || id === 'add-location') {
    const kind = id === 'add-site' ? 'site' : id === 'add-location' ? 'location' : 'folder'
    form.value = { parent_id: node?.id, name: '', kind }
    dialog.value = 'folder'
    return
  }
  if (id === 'add-parameter' && canAddParameter(node?.kind)) {
    form.value = { parent_id: node?.id, name: '', kind: 'parameter' }
    dialog.value = 'parameter'
    return
  }
  if (id === 'add-resource' && canAddResource(node?.kind)) {
    form.value = { parent_id: node?.id, name: '', kind: 'resource' }
    dialog.value = 'resource'
    return
  }
  if (id === 'create-device') {
    openCreateDevice(node)
    return
  }
  if (id === 'attach-device') {
    form.value = { parent_id: node?.id }
    attachDeviceId.value = null
    if (!devices.value.length) {
      try {
        devices.value = await getDevices()
      } catch {
        devices.value = []
      }
    }
    dialog.value = 'device'
    return
  }
  if (id === 'add-cli') {
    form.value = { parent_id: node?.id, name: '', kind: 'cli', platform: 'eos' }
    dialog.value = 'cli'
    return
  }
  if (id === 'create-service') {
    openCreateService(node)
    return
  }
  if (id === 'attach-service') {
    form.value = { parent_id: serviceParentId(node) }
    attachServiceId.value = null
    loadAttachableServices()
    dialog.value = 'attach-service'
    return
  }
  if (id === 'open-service' && node?.canonical_id) {
    selected.value = {
      key: String(node.canonical_id),
      id: node.canonical_id,
      title: node.service_label || node.title,
      kind: 'service',
      service_id: node.service_row_id,
    }
    loadNodeDetails(selected.value)
    return
  }
  if (id === 'remove-endpoint' && node) {
    runConfirmed({ kind: 'remove-endpoint', node, label: node.title })
    return
  }
  if (id === 'del' && node?.id) {
    runConfirmed({
      kind: node.kind === 'service' ? 'detach-service' : 'scope',
      id: node.id,
      label: node.title,
    })
  }
  if (id === 'detach' && node?.id) {
    runConfirmed({ kind: 'detach', id: node.id, label: node.title })
  }
  if (id === 'delete-service' && node) {
    openDeleteService(node)
  }
}

async function loadAttachableServices() {
  try {
    const rows = await getServices()
    const attached = new Set()
    for (const s of Object.values(scopesById.value)) {
      if (s.kind === 'service' && s.service_id) attached.add(s.service_id)
    }
    attachableServices.value = (rows ?? []).filter((s) => {
      if (!s.service_type) return false
      const cat = (s.service_id || '').slice(0, 2)
      if (cat === 'VL' || cat === 'VI' || cat === 'LF' || cat === 'LI') return false
      return !attached.has(s.id)
    })
  } catch {
    attachableServices.value = []
  }
}

// endpointDisc matches cfgmgmt.endpointDisc: VLAN if present and != 0,
// else sha256 of canonical JSON fields (empty → "0").
function canonicalJSON(v) {
  if (v === null || v === undefined) return 'null'
  if (typeof v === 'boolean') return v ? 'true' : 'false'
  if (typeof v === 'number') return Number.isFinite(v) ? JSON.stringify(v) : 'null'
  if (typeof v === 'string') {
    return JSON.stringify(v)
      .replace(/&/g, '\\u0026')
      .replace(/</g, '\\u003c')
      .replace(/>/g, '\\u003e')
  }
  if (Array.isArray(v)) return `[${v.map(canonicalJSON).join(',')}]`
  if (typeof v === 'object') {
    const keys = Object.keys(v).sort()
    return `{${keys.map((k) => `${JSON.stringify(k)}:${canonicalJSON(v[k])}`).join(',')}}`
  }
  return 'null'
}

function sha256hexSync(message) {
  const bytes = new TextEncoder().encode(message)
  const K = [
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ]
  const rotr = (n, x) => (x >>> n) | (x << (32 - n))
  let l = bytes.length
  const withBit = new Uint8Array(((l + 9 + 63) >> 6) << 6)
  withBit.set(bytes)
  withBit[l] = 0x80
  const view = new DataView(withBit.buffer)
  view.setUint32(withBit.length - 4, l * 8, false)
  let h0 = 0x6a09e667
  let h1 = 0xbb67ae85
  let h2 = 0x3c6ef372
  let h3 = 0xa54ff53a
  let h4 = 0x510e527f
  let h5 = 0x9b05688c
  let h6 = 0x1f83d9ab
  let h7 = 0x5be0cd19
  const w = new Uint32Array(64)
  for (let i = 0; i < withBit.length; i += 64) {
    for (let t = 0; t < 16; t++) w[t] = view.getUint32(i + t * 4, false)
    for (let t = 16; t < 64; t++) {
      const s0 = rotr(7, w[t - 15]) ^ rotr(18, w[t - 15]) ^ (w[t - 15] >>> 3)
      const s1 = rotr(17, w[t - 2]) ^ rotr(19, w[t - 2]) ^ (w[t - 2] >>> 10)
      w[t] = (w[t - 16] + s0 + w[t - 7] + s1) >>> 0
    }
    let a = h0
    let b = h1
    let c = h2
    let d = h3
    let e = h4
    let f = h5
    let g = h6
    let h = h7
    for (let t = 0; t < 64; t++) {
      const S1 = rotr(6, e) ^ rotr(11, e) ^ rotr(25, e)
      const ch = (e & f) ^ (~e & g)
      const t1 = (h + S1 + ch + K[t] + w[t]) >>> 0
      const S0 = rotr(2, a) ^ rotr(13, a) ^ rotr(22, a)
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const t2 = (S0 + maj) >>> 0
      h = g
      g = f
      f = e
      e = (d + t1) >>> 0
      d = c
      c = b
      b = a
      a = (t1 + t2) >>> 0
    }
    h0 = (h0 + a) >>> 0
    h1 = (h1 + b) >>> 0
    h2 = (h2 + c) >>> 0
    h3 = (h3 + d) >>> 0
    h4 = (h4 + e) >>> 0
    h5 = (h5 + f) >>> 0
    h6 = (h6 + g) >>> 0
    h7 = (h7 + h) >>> 0
  }
  return [h0, h1, h2, h3, h4, h5, h6, h7].map((n) => n.toString(16).padStart(8, '0')).join('')
}

function endpointDisc(fields) {
  const m = fields && typeof fields === 'object' && !Array.isArray(fields) ? fields : {}
  if (Object.prototype.hasOwnProperty.call(m, 'vlan')) {
    const n = Number(m.vlan)
    if (Number.isFinite(n) && n !== 0) return String(Math.trunc(n))
  }
  const keys = Object.keys(m)
  if (!keys.length) return '0'
  const canon = canonicalJSON(m)
  if (!canon || canon === '{}') return '0'
  return sha256hexSync(canon)
}

function endpointIdentityOf(ep, serviceId) {
  return `${serviceId}:${ep.role}:${ep.device_id}:${ep.interface_id}:${endpointDisc(ep.fields)}`
}

function endpointMatchesRef(ep, node) {
  const sid = node.service_row_id ?? node.service_id
  const ident = endpointIdentityOf(ep, sid)
  if (node.identity) return node.identity === ident
  if (node.key && String(node.key).startsWith('ref:')) return node.key === `ref:${ident}`
  return (
    ep.role === node.role &&
    Number(ep.device_id) === Number(node.device_id) &&
    Number(ep.interface_id) === Number(node.interface_id) &&
    endpointDisc(ep.fields) === String(node.disc ?? '0')
  )
}

function endpointPutBody(rows) {
  return {
    endpoints: rows.map((ep) => ({
      role: ep.role,
      device_id: ep.device_id,
      interface_id: ep.interface_id,
      fields: ep.fields || {},
    })),
  }
}

function putEndpoints(serviceId, rows) {
  return putServiceEndpoints(serviceId, endpointPutBody(rows))
}

function onRebind({ ref, target }) {
  if (!ref?.service_row_id || !target?.interface_id || !target?.device_id) return
  getServiceEndpoints(ref.service_row_id)
    .then((rows) => {
      const next = (rows ?? []).map((ep) => {
        if (!endpointMatchesRef(ep, ref)) return ep
        return {
          role: ep.role,
          device_id: target.device_id,
          interface_id: target.interface_id,
          fields: ep.fields || {},
        }
      })
      return putEndpoints(ref.service_row_id, next)
    })
    .then(() => {
      reloadKey.value += 1
      loadScopesIndex()
    })
    .catch((err) => {
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Rebind failed.') })
    })
}

function onMove({ id, parent_id, sort_order }) {
  const body = { parent_id }
  if (sort_order != null) body.sort_order = sort_order
  moveScope(id, body)
    .then(() => {
      reloadKey.value += 1
      loadScopesIndex()
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Move failed.') }),
    )
}

function saveDialog() {
  saving.value = true
  let req
  if (dialog.value === 'folder') {
    const name = (form.value.name ?? '').trim()
    if (!name) {
      saving.value = false
      return
    }
    req = createScope({
      parent_id: form.value.parent_id,
      name,
      kind: form.value.kind || 'folder',
    })
  } else if (dialog.value === 'parameter') {
    const name = (form.value.name ?? '').trim()
    if (!name) {
      saving.value = false
      return
    }
    req = createScope({
      parent_id: form.value.parent_id,
      name,
      kind: 'parameter',
    })
  } else if (dialog.value === 'resource') {
    const name = (form.value.name ?? '').trim()
    if (!name) {
      saving.value = false
      return
    }
    req = createScope({
      parent_id: form.value.parent_id,
      name,
      kind: 'resource',
    })
  } else if (dialog.value === 'device') {
    if (!attachDeviceId.value) {
      saving.value = false
      return
    }
    req = createScope({
      parent_id: form.value.parent_id,
      kind: 'device',
      device_id: attachDeviceId.value,
    })
  } else if (dialog.value === 'cli') {
    const platform = optionValue(form.value.platform) ?? ''
    let name = (form.value.name ?? '').trim()
    if (form.value.catalog) {
      const typeId = optionValue(form.value.service_type_id)
      const type = serviceTypes.value.find((t) => t.id === typeId)
      if (!typeId || !type) {
        saving.value = false
        toast.add({ color: 'error', title: 'Error', description: 'Service type is required.' })
        return
      }
      if (!name) name = platform || 'cli'
      req = ensureCatalogTypeFolder(type.name).then((parentId) =>
        createScope({
          parent_id: parentId,
          name,
          kind: 'cli',
          platform,
          payload_kind: 'cli',
          service_type_id: typeId,
        }),
      )
    } else {
      if (!name) {
        saving.value = false
        return
      }
      req = createScope({
        parent_id: form.value.parent_id,
        name,
        kind: 'cli',
        platform,
        payload_kind: 'cli',
      })
    }
  } else if (dialog.value === 'create-service') {
    if (createStep.value !== 'form') {
      saving.value = false
      return
    }
    createSubmitted.value = true
    const def = createDefinition.value
    if (!def?.name) {
      saving.value = false
      return
    }
    if ((def.connection_types ?? []).length && !createConnectionTypeId.value) {
      saving.value = false
      return
    }
    const fields = { ...createFields.value }
    if (schemaMissingRequired(def.schema, fields)) {
      saving.value = false
      return
    }
    if (!endpointsReady(def.interfaces, createEndpoints.value)) {
      saving.value = false
      return
    }
    const category = optionValue(form.value.category) || 'CN'
    const company = optionValue(form.value.company)
    const realizeId = fieldServiceId(fields)
    const endpointsBody = { endpoints: createEndpointsBody() }
    const afterNode = (node, servicePk) => {
      createResult.value = node
      return putServiceEndpoints(servicePk, endpointsBody).then(() => {
        selectCreatedNode(node)
        return node
      })
    }
    if (realizeId) {
      req = updateServiceRowType(realizeId, {
        service_type: def.name,
        fields,
        connection_type_id: createConnectionTypeId.value || null,
        bandwidth_mbps: Number(fields.bandwidth_mbps) || 0,
        max_mac_addresses: Number(fields.max_mac_addresses) || 0,
      })
        .then(() =>
          createScope({
            parent_id: form.value.parent_id,
            kind: 'service',
            service_id: realizeId,
          }).catch((err) => swallowAttachConflict(err, findServiceScope(listScopes, realizeId))),
        )
        .then((node) =>
          afterNode(node || { id: 0, name: '', kind: 'service', service_id: realizeId }, realizeId),
        )
    } else if (createResult.value?.service_id) {
      req = afterNode(createResult.value, createResult.value.service_id)
    } else {
      req = createScope({
        parent_id: form.value.parent_id,
        kind: 'service',
        attach: {
          category,
          service_type: def.name,
          company,
          fields,
          connection_type_id: createConnectionTypeId.value || null,
        },
      }).then((node) => afterNode(node, node.service_id))
    }
  } else if (dialog.value === 'attach-service') {
    if (!attachServiceId.value) {
      saving.value = false
      return
    }
    req = createScope({
      parent_id: form.value.parent_id,
      kind: 'service',
      service_id: attachServiceId.value,
    })
  } else if (dialog.value === 'rename') {
    const name = (form.value.name ?? '').trim()
    if (!name || !form.value.id) {
      saving.value = false
      return
    }
    req = updateScope(form.value.id, { name })
  }
  if (!req) {
    saving.value = false
    return
  }
  req
    .then((node) => {
      const wasRename = dialog.value === 'rename'
      const wasCatalogCLI = dialog.value === 'cli' && form.value.catalog
      dialog.value = null
      reloadKey.value += 1
      loadScopesIndex()
      if (wasCatalogCLI && node?.id) {
        catalogTab.value = 'cli'
        selectCatalogCLI(node)
        return
      }
      if (wasRename && node?.id && selected.value?.id === node.id) {
        selected.value = { ...selected.value, title: node.name }
      }
      if (
        node?.id &&
        (node.kind === 'parameter' || node.kind === 'cli' || node.kind === 'resource')
      ) {
        selected.value = {
          key: String(node.id),
          id: node.id,
          title: node.name,
          kind: node.kind,
          platform: node.platform,
          payload_kind: node.payload_kind,
          service_type_id: node.service_type_id,
          enabled: node.enabled,
          payload: node.payload,
        }
        loadNodeDetails(selected.value)
      }
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Request failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

function serviceRowIdOf(node) {
  return node?.service_id || node?.service_row_id || null
}

function openDeleteService(node) {
  const serviceId = serviceRowIdOf(node)
  if (!serviceId) return
  runConfirmed({
    kind: 'delete-service',
    id: node.id,
    serviceId,
    label: node.title,
  })
}

async function runConfirmed(c) {
  if (!c) return
  let ok
  if (c.kind === 'detach') {
    ok = await ask({
      title: 'Confirm detach',
      message: `Detach ${c.label} from the tree?`,
      detail: 'The device remains in inventory.',
    })
  } else if (c.kind === 'detach-service') {
    ok = await ask({
      title: 'Confirm detach',
      message: `Detach ${c.label} from the tree?`,
      detail: 'The service remains in inventory.',
    })
  } else if (c.kind === 'delete-service') {
    ok = await confirmDelete(
      c.label,
      'This removes it from NetBox, unrealizes it from all involved devices, and deletes the inventory row. This cannot be undone.',
    )
  } else if (c.kind === 'remove-endpoint') {
    ok = await confirmDelete(`endpoint ${c.label}`, 'This removes it from the service.')
  } else if (c.kind === 'variable') {
    ok = await confirmDelete(`variable ${c.label}`)
  } else if (c.kind === 'type') {
    ok = await confirmDelete(`service definition ${c.label}`)
  } else if (c.kind === 'macro') {
    ok = await confirmDelete(`macro ${c.label}`)
  } else if (c.kind === 'assignment') {
    ok = await confirmDelete(`assignment ${c.label}`)
  } else if (c.kind === 'catalog-cli') {
    ok = await confirmDelete(c.label)
  } else {
    ok = await confirmDelete(c.label || 'item')
  }
  if (!ok) return
  confirm.value = c
  performDelete()
}

// Full teardown: drop NetBox objects, unrealize CLI on every involved
// device, then delete the inventory row (Lime-sourced rows 403).
function deleteServiceFromTree(serviceId) {
  return deleteService(serviceId, {
    remove_from_netbox: true,
    remove_from_device: true,
  })
}

function performDelete() {
  const c = confirm.value
  if (!c) return
  saving.value = true
  let req
  if (c.kind === 'scope' || c.kind === 'detach-service' || c.kind === 'catalog-cli') {
    req = deleteScope(c.id).then(() => {
      if (c.kind === 'catalog-cli' && catalogCLI.value?.id === c.id) {
        catalogCLI.value = null
        catalogAssignments.value = []
      }
    })
  }
  if (c.kind === 'detach') req = detachScope(c.id)
  if (c.kind === 'delete-service' && c.serviceId) {
    req = deleteServiceFromTree(c.serviceId).then(() => {
      if (
        selected.value?.id === c.id ||
        selected.value?.service_id === c.serviceId ||
        selected.value?.service_row_id === c.serviceId
      ) {
        selected.value = null
        assignments.value = []
      }
    })
  }
  if (c.kind === 'remove-endpoint' && c.node) {
    const node = c.node
    req = getServiceEndpoints(node.service_row_id).then((rows) => {
      const next = (rows ?? []).filter((ep) => !endpointMatchesRef(ep, node))
      return putEndpoints(node.service_row_id, next)
    })
  }
  if (c.kind === 'variable') req = deleteVariable(c.id).then(loadVariables)
  if (c.kind === 'type') req = deleteServiceType(c.id).then(loadTypes)
  if (c.kind === 'macro') req = deleteMacro(c.id).then(loadMacros)
  if (c.kind === 'assignment')
    req = deleteAssignment(c.id).then(() => loadNodeDetails(selected.value))
  if (!req) {
    saving.value = false
    return
  }
  req
    .then(() => {
      confirm.value = null
      if (
        c.kind === 'variable' ||
        c.kind === 'type' ||
        c.kind === 'macro' ||
        c.kind === 'assignment'
      ) {
        dialog.value = null
      }
      if (c.kind === 'delete-service') {
        toast.add({
          color: 'success',
          title: 'Successful',
          description: 'Service deleted',
          duration: 3000,
        })
      }
      if (
        c.kind === 'scope' ||
        c.kind === 'catalog-cli' ||
        c.kind === 'detach' ||
        c.kind === 'detach-service' ||
        c.kind === 'delete-service' ||
        c.kind === 'remove-endpoint'
      ) {
        reloadKey.value += 1
        loadScopesIndex()
      }
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Error',
        description: errMsg(err, c.kind === 'detach' ? 'Detach failed.' : 'Delete failed.'),
      })
    })
    .finally(() => {
      saving.value = false
    })
}

async function loadVariables() {
  try {
    variables.value = (await listVariables()) ?? []
  } catch (err) {
    toast.add({
      color: 'error',
      title: 'Error',
      description: errMsg(err, 'Failed to load variables.'),
    })
  }
}
async function loadTypes() {
  serviceTypes.value = await listServiceTypes().catch(() => [])
}
async function loadMacros() {
  macros.value = await listMacros().catch(() => [])
}

function optionValue(v) {
  if (v && typeof v === 'object' && !Array.isArray(v) && 'value' in v) return v.value
  return v
}

function openVar(row) {
  formError.value = ''
  form.value = row
    ? {
        ...row,
        type: optionValue(row.type) || 'string',
        default_text:
          row.secret || row.type === 'secret'
            ? ''
            : row.default_value != null
              ? typeof row.default_value === 'string'
                ? row.default_value
                : JSON.stringify(row.default_value)
              : '',
        constraints_text: row.constraints != null ? JSON.stringify(row.constraints, null, 2) : '',
      }
    : {
        name: '',
        type: 'string',
        required: false,
        secret: false,
        default_text: '',
        constraints_text: '',
      }
  dialog.value = 'variable'
}

function parseJSON(text, fallback) {
  const s = (text ?? '').trim()
  if (!s) return fallback
  return JSON.parse(s)
}

function parseDefault(text, type) {
  const s = (text ?? '').trim()
  if (!s) return undefined
  try {
    return JSON.parse(s)
  } catch {
    if (type === 'int' || type === 'vlan' || type === 'bool' || type === 'list' || type === 'map') {
      throw new Error('Default must be valid JSON for this type.')
    }
    return s
  }
}

function saveVariable() {
  formError.value = ''
  const name = (form.value.name ?? '').trim()
  const type = optionValue(form.value.type)
  if (!name) {
    formError.value = 'Name is required.'
    return
  }
  if (!type) {
    formError.value = 'Type is required.'
    return
  }
  saving.value = true
  let defaultValue
  let constraints
  try {
    defaultValue = parseDefault(form.value.default_text, type)
    constraints = parseJSON(form.value.constraints_text, undefined)
  } catch (e) {
    saving.value = false
    formError.value = e.message || 'Default/constraints must be valid JSON.'
    toast.add({ color: 'error', title: 'Error', description: formError.value })
    return
  }
  const payload = {
    name,
    type,
    description: form.value.description ?? '',
    required: !!form.value.required,
    secret: !!form.value.secret || type === 'secret',
  }
  if (defaultValue !== undefined) payload.default_value = defaultValue
  if (constraints !== undefined) payload.constraints = constraints
  if (payload.secret) {
    const raw = (form.value.default_text ?? '').trim()
    if (!raw || raw === '***' || raw === '"***"') {
      delete payload.default_value
    }
  }
  const req = form.value.id ? updateVariable(form.value.id, payload) : createVariable(payload)
  req
    .then(() => {
      dialog.value = null
      toast.add({
        color: 'success',
        title: 'Successful',
        description: form.value.id ? 'Variable updated' : 'Variable created',
      })
      return loadVariables()
    })
    .catch((err) => {
      formError.value = errMsg(err, 'Save failed.')
      toast.add({ color: 'error', title: 'Error', description: formError.value })
    })
    .finally(() => {
      saving.value = false
    })
}

function openAssign(row) {
  const def = variables.value.find((v) => v.id === row?.variable_def_id)
  const val = row?.value
  form.value = row?.variable_def_id
    ? {
        id: row.id,
        variable_def_id: row.variable_def_id,
        value_text:
          val == null || typeof val === 'string' ? (val ?? '') : JSON.stringify(val, null, 2),
        value_bool: !!val,
        value_number:
          typeof val === 'number' ? val : val == null || val === '' ? null : Number(val),
      }
    : { variable_def_id: null, value_text: '', value_bool: false, value_number: null }
  if (def) form.value.variable_def_id = def.id
  dialog.value = 'assign'
}

function assignmentValue(def) {
  const type = def?.type
  if (type === 'bool') return !!form.value.value_bool
  if (type === 'int' || type === 'vlan') {
    const n = form.value.value_number
    return n === null || n === undefined || n === '' ? null : Number(n)
  }
  const raw = optionValue(form.value.value_text)
  if (type === 'list' || type === 'map') {
    const s = (raw ?? '').toString().trim()
    if (!s) return null
    return JSON.parse(s)
  }
  if (raw === null || raw === undefined) return null
  if (typeof raw === 'string') {
    const s = raw.trim()
    return s === '' ? null : s
  }
  return raw
}

function saveAssign() {
  const defId = optionValue(form.value.variable_def_id)
  const scopeId = selected.value?.id
  if (!scopeId || !defId) return
  const def = variables.value.find((v) => v.id === defId)
  saving.value = true
  let value
  try {
    value = assignmentValue(def)
  } catch {
    saving.value = false
    toast.add({
      color: 'error',
      title: 'Error',
      description: 'Value must be valid JSON for this type.',
    })
    return
  }
  const payload = {
    variable_def_id: defId,
    scope_id: scopeId,
  }
  const secret = !!(def && (def.secret || def.type === 'secret'))
  if (!(secret && value === '***')) {
    payload.value = value
  }
  upsertAssignment(payload)
    .then(() => {
      dialog.value = null
      return loadNodeDetails(selected.value)
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Save failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

function loadMatrix() {
  const start = matrixStart.value
  if (!start?.id || !matrixVar.value) {
    matrixRows.value = []
    return
  }
  getMatrix(start.id, matrixVar.value)
    .then((rows) => {
      matrixRows.value = rows
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Matrix failed.') }),
    )
}

function cloneJSON(v, fallback) {
  try {
    return JSON.parse(JSON.stringify(v ?? fallback))
  } catch {
    return fallback
  }
}

function emptyInterfaces() {
  return { min: 0, max: 0, unique: false, fields: [] }
}

function openType(row) {
  form.value = row
    ? {
        id: row.id,
        name: row.name,
        description: row.description ?? '',
        schema: cloneJSON(row.schema, []),
        interfaces: {
          min: row.interfaces?.min ?? 0,
          max: row.interfaces?.max ?? 0,
          unique: !!row.interfaces?.unique,
          fields: cloneJSON(row.interfaces?.fields, []),
        },
        sync_source: row.sync_source ?? '',
        netbox_type: row.netbox_type ?? '',
        connection_types: (row.connection_types ?? []).map((ct) => ({
          id: ct.id,
          name: ct.name,
          has_image: !!ct.has_image,
          image_url: ct.image_url,
          file: null,
          preview: ct.has_image ? ct.image_url : '',
          clearImage: false,
        })),
      }
    : {
        name: '',
        description: '',
        schema: [],
        interfaces: emptyInterfaces(),
        sync_source: '',
        netbox_type: '',
        connection_types: [],
      }
  dialog.value = 'type'
}

function toNum(v) {
  if (v === null || v === undefined || v === '') return undefined
  const n = Number(v)
  return Number.isFinite(n) ? n : undefined
}

function serializeDefault(v) {
  if (v === undefined || v === null) return undefined
  if (typeof v === 'string' && v.trim() === '') return undefined
  if (v && typeof v === 'object' && !Array.isArray(v) && 'value' in v) {
    return serializeDefault(v.value)
  }
  return v
}

function serializeField(f, named) {
  const type = optionValue(f?.type) || 'string'
  const out = { type }
  if (named) {
    out.name = (f.name || '').trim()
    out.required = !!f.required
    const d = serializeDefault(f.default)
    if (d !== undefined) out.default = d
  }
  if (f.description) out.description = f.description
  if (type === 'int' || type === 'vlan' || type === 'list') {
    const min = toNum(f.min)
    const max = toNum(f.max)
    if (min != null) out.min = min
    if (max != null) out.max = max
  }
  if (type === 'int' && f.unit) out.unit = f.unit
  if (type === 'bool') {
    if (f.bool_true_label) out.bool_true_label = f.bool_true_label
    if (f.bool_false_label) out.bool_false_label = f.bool_false_label
  }
  if (type === 'enum') {
    out.enum = (f.enum ?? [])
      .map((e) => ({ label: (e.label || '').trim(), value: (e.value || '').trim() }))
      .filter((e) => e.value)
  }
  if ((type === 'prefix' || type === 'ipv4_prefix' || type === 'ipv6_prefix') && f.resource) {
    out.resource = String(f.resource).trim()
  }
  if (type === 'list') {
    out.items = serializeField(f.items || { type: 'string' }, false)
  }
  return out
}

function addConnectionType() {
  form.value.connection_types = [
    ...(form.value.connection_types ?? []),
    { name: '', file: null, preview: '', has_image: false, clearImage: false },
  ]
}

function removeConnectionType(i) {
  const next = [...(form.value.connection_types ?? [])]
  const ct = next[i]
  if (ct?.preview?.startsWith('blob:')) URL.revokeObjectURL(ct.preview)
  next.splice(i, 1)
  form.value.connection_types = next
}

function onConnectionImage(ct, event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  if (file.type !== 'image/png' && file.type !== 'image/webp') {
    toast.add({ color: 'error', title: 'Error', description: 'Image must be PNG or WebP.' })
    return
  }
  if (file.size > 512 * 1024) {
    toast.add({ color: 'error', title: 'Error', description: 'Image exceeds 512KiB.' })
    return
  }
  if (ct.preview?.startsWith('blob:')) URL.revokeObjectURL(ct.preview)
  ct.file = file
  ct.clearImage = false
  ct.preview = URL.createObjectURL(file)
}

function clearConnectionImage(ct) {
  if (ct.preview?.startsWith('blob:')) URL.revokeObjectURL(ct.preview)
  ct.file = null
  ct.preview = ''
  ct.has_image = false
  ct.clearImage = true
}

async function saveType() {
  saving.value = true
  const payload = {
    name: form.value.name,
    description: form.value.description ?? '',
    schema: (form.value.schema ?? []).map((f) => serializeField(f, true)),
    interfaces: {
      min: toNum(form.value.interfaces?.min) ?? 0,
      max: toNum(form.value.interfaces?.max) ?? 0,
      unique: !!form.value.interfaces?.unique,
      fields: (form.value.interfaces?.fields ?? []).map((f) => serializeField(f, true)),
    },
    sync_source: optionValue(form.value.sync_source) || '',
    netbox_type: optionValue(form.value.netbox_type) || '',
    connection_types: (form.value.connection_types ?? []).map((ct, i) => ({
      ...(ct.id ? { id: ct.id } : {}),
      name: (ct.name || '').trim(),
      sort_order: i,
    })),
  }
  try {
    const saved = form.value.id
      ? await updateCatalogServiceType(form.value.id, payload)
      : await createServiceType(payload)
    form.value.id = saved.id
    const cts = saved.connection_types ?? []
    form.value.connection_types = (form.value.connection_types ?? []).map((ct) => {
      const name = (ct.name || '').trim()
      const match = cts.find((s) => (ct.id && s.id === ct.id) || s.name === name)
      return match ? { ...ct, id: match.id, name: match.name || ct.name } : ct
    })
    for (const ct of form.value.connection_types) {
      if (!ct.id) continue
      if (ct.file) {
        await putConnectionTypeImage(saved.id, ct.id, ct.file, ct.file.type)
        ct.file = null
        ct.clearImage = false
        ct.has_image = true
      } else if (ct.clearImage) {
        await putConnectionTypeImage(saved.id, ct.id, new Blob([]))
        ct.clearImage = false
        ct.has_image = false
      }
    }
    dialog.value = null
    await loadTypes()
  } catch (err) {
    toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Save failed.') })
  } finally {
    saving.value = false
  }
}

function openMacro(row) {
  form.value = row ? { ...row } : { name: '', body: '' }
  dialog.value = 'macro'
}

function saveMacro() {
  saving.value = true
  const payload = { name: form.value.name, body: form.value.body ?? '' }
  const req = form.value.id ? updateMacro(form.value.id, payload) : createMacro(payload)
  req
    .then(() => {
      dialog.value = null
      return loadMacros()
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Save failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

const previewText = computed(() => {
  const sources = preview.value?.sources ?? []
  if (!sources.length) return ''
  return sources
    .map((src) => {
      const title = [src.source, src.kind].filter(Boolean).join(' — ')
      const body = src.error ? `error: ${src.error}` : (src.commands ?? []).join('\n')
      return `===== ${title} =====\n${body}`
    })
    .join('\n\n')
})

function runPreview() {
  if (!previewDeviceId.value) return
  previewLoading.value = true
  renderConfig({ device_id: previewDeviceId.value })
    .then((data) => {
      preview.value = data
      previewOpen.value = true
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Render failed.') }),
    )
    .finally(() => {
      previewLoading.value = false
    })
}

function startTreeResize(event) {
  event.preventDefault()
  treeResizing.value = true
  const startX = event.clientX
  const startWidth = treeWidth.value
  const parent = event.currentTarget?.parentElement
  const max = Math.max(TREE_WIDTH_MIN, Math.floor((parent?.clientWidth ?? window.innerWidth) * 0.7))
  document.body.style.cursor = 'col-resize'
  function onMove(moveEvent) {
    const next = startWidth + (moveEvent.clientX - startX)
    treeWidth.value = Math.min(max, Math.max(TREE_WIDTH_MIN, next))
  }
  function onUp() {
    treeResizing.value = false
    document.body.style.cursor = ''
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    localStorage.setItem(TREE_WIDTH_KEY, String(treeWidth.value))
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

async function loadScopesIndex() {
  try {
    const rows = await listScopes()
    const m = {}
    for (const s of rows ?? []) m[s.id] = s
    scopesById.value = m
  } catch {
    scopesById.value = {}
  }
}

const scopeList = computed(() => Object.values(scopesById.value))

function openBundle(mode) {
  bundleMode.value = mode
  bundleOpen.value = true
}

function onBundleImported() {
  reloadKey.value += 1
  loadScopesIndex()
  loadTypes()
  loadMacros()
  loadVariables()
}

function onInspectorSaved() {
  draftEndpoint.value = null
  reloadKey.value += 1
  loadScopesIndex()
  if (selected.value?.id) loadNodeDetails(selected.value)
}

function deleteEditedVariable() {
  if (!form.value?.id) return
  runConfirmed({ kind: 'variable', id: form.value.id, label: form.value.name })
}

function deleteEditedType() {
  if (!form.value?.id) return
  runConfirmed({ kind: 'type', id: form.value.id, label: form.value.name })
}

function deleteEditedMacro() {
  if (!form.value?.id) return
  runConfirmed({ kind: 'macro', id: form.value.id, label: form.value.name })
}

function deleteEditedAssignment() {
  if (!form.value?.id) return
  const name =
    variables.value.find((v) => v.id === form.value.variable_def_id)?.name || 'assignment'
  runConfirmed({ kind: 'assignment', id: form.value.id, label: name })
}

function siteIdForScope(id) {
  let current = id
  const seen = new Set()
  while (current && !seen.has(current)) {
    seen.add(current)
    const scope = scopesById.value[current]
    if (!scope) break
    if (scope.site_id) return scope.site_id
    current = scope.parent_id
  }
  return 0
}

function globalScopeId() {
  const root = Object.values(scopesById.value).find(
    (s) => s.kind === 'folder' && s.name === 'global' && !s.parent_id,
  )
  return root?.id ?? null
}

async function childFolder(parentId, name) {
  const found = Object.values(scopesById.value).find(
    (s) => s.parent_id === parentId && s.kind === 'folder' && s.name === name,
  )
  if (found) return found
  const created = await createScope({ parent_id: parentId, name, kind: 'folder' })
  scopesById.value = { ...scopesById.value, [created.id]: created }
  return created
}

// Translation CLI still needs a parent row. The catalog dialog hides that folder.
async function ensureCatalogTypeFolder(typeName) {
  await loadScopesIndex()
  const rootId = globalScopeId()
  if (!rootId) throw new Error('global scope is missing')
  const catalog = await childFolder(rootId, '_catalog')
  const cli = await childFolder(catalog.id, 'cli')
  const folder = await childFolder(cli.id, typeName)
  return folder.id
}

function selectCatalogCLI(row) {
  if (!row?.id) return
  catalogCLI.value = {
    key: String(row.id),
    id: row.id,
    title: row.name,
    kind: 'cli',
    platform: row.platform,
    payload_kind: row.payload_kind,
    service_type_id: row.service_type_id,
    enabled: row.enabled,
    payload: row.payload,
  }
  listAssignments(row.id)
    .then((rows) => {
      catalogAssignments.value = rows ?? []
    })
    .catch(() => {
      catalogAssignments.value = []
    })
}

function openCatalogCLICreate() {
  form.value = {
    catalog: true,
    name: '',
    kind: 'cli',
    platform: 'eos',
    service_type_id: serviceTypes.value[0]?.id ?? null,
  }
  dialog.value = 'cli'
}

function deleteCatalogCLI() {
  if (!catalogCLI.value?.id) return
  runConfirmed({
    kind: 'catalog-cli',
    id: catalogCLI.value.id,
    label: `CLI object ${catalogCLI.value.title}`,
  })
}

function onCatalogInspectorSaved() {
  loadScopesIndex().then(() => {
    const row = scopesById.value[catalogCLI.value?.id]
    if (row) selectCatalogCLI(row)
  })
}

function openCreateDevice(node) {
  createDeviceParentId.value = node?.id || globalScopeId()
  createDeviceSiteId.value = siteIdForScope(node?.id) || 0
  createDeviceOpen.value = true
}

async function onDeviceCreated(device) {
  const parent = createDeviceParentId.value
  if (parent && device?.id) {
    try {
      await createScope({ parent_id: parent, kind: 'device', device_id: device.id })
    } catch (err) {
      toast.add({
        color: 'error',
        title: 'Device created',
        description: errMsg(err, 'Could not place it in the tree.'),
      })
    }
  }
  reloadKey.value += 1
  loadScopesIndex()
  if (device?.id) {
    deviceDetailId.value = device.id
    deviceDetailOpen.value = true
  }
}

function onDocClick() {
  if (menu.value.open) closeMenu()
}

onMounted(() => {
  document.addEventListener('click', onDocClick)
  loadVariables()
  loadTypes()
  loadMacros()
  loadScopesIndex()
  getDevices()
    .then((d) => {
      devices.value = d ?? []
    })
    .catch(() => {})
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onDocClick)
  document.body.style.cursor = ''
})
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-3 shrink-0">
      <h4 class="m-0">Config</h4>
      <div class="flex gap-2">
        <UButton
          v-if="authStore.canWrite"
          icon="i-lucide-plus"
          variant="outline"
          color="neutral"
          label="New device"
          @click="openCreateDevice(null)"
        />
        <UButton
          v-if="authStore.canWrite"
          icon="i-lucide-plus"
          variant="outline"
          color="neutral"
          label="New service"
          @click="openCreateService(null)"
        />
        <UButton
          icon="i-lucide-download"
          variant="outline"
          color="neutral"
          label="Export"
          @click="openBundle('export')"
        />
        <UButton
          v-if="authStore.canWrite"
          icon="i-lucide-upload"
          variant="outline"
          color="neutral"
          label="Import"
          @click="openBundle('import')"
        />
        <UButton
          icon="i-lucide-library"
          variant="outline"
          color="neutral"
          label="Catalog"
          @click="catalogOpen = true"
        />
      </div>
    </div>
    <UTabs
      v-model="tab"
      :items="tabItems"
      class="min-h-0 flex-1"
      :ui="{
        root: 'items-stretch',
        list: 'shrink-0',
        content: 'min-h-0 flex-1 overflow-auto lg:overflow-hidden',
      }"
    >
      <template #tree>
        <div
          class="flex min-h-0 h-full flex-1 flex-col overflow-auto py-3 lg:flex-row lg:overflow-hidden"
          :class="{ 'select-none': treeResizing }"
        >
          <div
            class="flex min-h-80 flex-col overflow-hidden max-lg:!w-full lg:min-h-0 lg:shrink-0"
            :style="{ width: treeWidth + 'px' }"
          >
            <div class="flex flex-wrap gap-2 items-center mb-2 shrink-0">
              <SearchInput
                v-model="filter"
                placeholder="Filter..."
                class="w-56"
                @update:model-value="applyFilter"
              />
              <InfoPopover label="About the config tree">
                <ul>
                  <li>Add parameter objects, baseline CLI, and services from the context menu.</li>
                  <li>
                    Service-translation CLI, variables, definitions, and macros are in Catalog.
                  </li>
                </ul>
              </InfoPopover>
              <UButton
                icon="i-lucide-unfold-vertical"
                variant="outline"
                color="neutral"
                size="sm"
                title="Expand one level"
                @click="treeRef?.expandOneLevel()"
              />
              <UButton
                icon="i-lucide-fold-vertical"
                variant="outline"
                color="neutral"
                size="sm"
                title="Collapse all"
                @click="treeRef?.collapseAll()"
              />
            </div>
            <ConfigScopeTree
              ref="treeRef"
              :reload-key="reloadKey"
              :can-write="authStore.canWrite"
              class="min-h-0 flex-1"
              @contextmenu="onContextMenu"
              @select="onSelect"
              @move="onMove"
              @rebind="onRebind"
              @dblclick="onTreeDblClick"
            />
          </div>
          <div
            class="hidden lg:block w-1 shrink-0 cursor-col-resize self-stretch hover:bg-primary/30"
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize config tree"
            @mousedown="startTreeResize"
          />
          <div
            class="mt-4 flex min-h-80 min-w-0 flex-1 flex-col overflow-hidden lg:mt-0 lg:min-h-0 lg:pl-3"
          >
            <ConfigNodeInspector
              class="flex min-h-0 flex-1 flex-col gap-3 overflow-auto"
              :selected="selected"
              :assignments="assignments"
              :resolved="resolved"
              :variables="variables"
              :service-types="serviceTypes"
              :macros="macros"
              :can-write="authStore.canWrite"
              :draft-endpoint="draftEndpoint"
              cli-role="baseline"
              @assign="openAssign"
              @saved="onInspectorSaved"
              @delete-service="openDeleteService"
            />
            <div class="shrink-0 border-t border-default pt-3 mt-3 flex flex-col gap-2">
              <div class="flex items-center gap-1">
                <h5 class="m-0">Preview</h5>
                <InfoPopover label="About preview">
                  <ul>
                    <li>Desired CLI for a device: baseline CLI plus terminating services.</li>
                    <li>Does not contact the device.</li>
                  </ul>
                </InfoPopover>
              </div>
              <div class="flex flex-wrap gap-2 items-end">
                <div class="min-w-0 flex-1">
                  <label class="block font-bold mb-1">Device</label>
                  <USelectMenu
                    v-model="previewDeviceId"
                    :items="deviceOptions"
                    value-key="value"
                    label-key="label"
                    placeholder="Device"
                    class="w-full max-w-64"
                  />
                </div>
                <UButton
                  label="Render"
                  :disabled="!previewDeviceId"
                  :loading="previewLoading"
                  @click="runPreview"
                />
              </div>
            </div>
          </div>
        </div>
      </template>

      <template #matrix>
        <div class="flex h-full min-h-0 flex-col gap-3 overflow-auto py-3">
          <InfoPopover label="About the matrix">
            <ul>
              <li>Select a tree node, then a variable.</li>
              <li>Rows are interfaces under that folder or device.</li>
              <li>A parameter, CLI object, or service uses the nearest such ancestor.</li>
              <li>Source is the parameter object when the winning assignment lives there.</li>
            </ul>
          </InfoPopover>
          <div class="flex flex-wrap gap-2 items-end">
            <div>
              <label class="block font-bold mb-1">Variable</label>
              <USelectMenu
                v-model="matrixVar"
                :items="varOptions"
                value-key="value"
                label-key="label"
                placeholder="Variable"
                class="w-56"
              />
            </div>
            <UButton label="Load" :disabled="!matrixStart?.id || !matrixVar" @click="loadMatrix" />
            <SearchInput v-model="matrixSearch" class="w-56" />
          </div>
          <UTable
            :data="filteredMatrix"
            :columns="[
              { accessorKey: 'device_name', header: 'Device' },
              { accessorKey: 'interface_name', header: 'Interface' },
              { accessorKey: 'value', header: 'Value' },
              { accessorKey: 'source_name', header: 'Source' },
            ]"
            :empty="matrixEmpty"
          >
            <template #value-cell="{ row }">
              {{ row.original.error || JSON.stringify(row.original.value) }}
            </template>
          </UTable>
        </div>
      </template>
    </UTabs>
  </div>

  <ConfigBundleDialog
    :open="bundleOpen"
    :mode="bundleMode"
    :can-write="authStore.canWrite"
    :service-types="serviceTypes"
    :macros="macros"
    :scopes="scopeList"
    @update:open="(v) => (bundleOpen = v)"
    @imported="onBundleImported"
  />

  <UModal
    v-model:open="catalogOpen"
    :dismissible="false"
    title="Catalog"
    :ui="{
      overlay: 'bg-elevated/80',
      content: 'w-[90vw] h-[90vh] sm:max-w-none flex flex-col',
      body: 'flex min-h-0 flex-1 flex-col overflow-hidden',
    }"
  >
    <template #body>
      <div class="mb-3 shrink-0">
        <InfoPopover label="About the catalog">
          <ul>
            <li>Definitions, service-translation CLI, and peering templates.</li>
            <li>Baseline CLI stays on the tree. Its parent decides which devices it applies to.</li>
          </ul>
        </InfoPopover>
      </div>
      <UTabs
        v-model="catalogTab"
        :items="catalogTabItems"
        class="flex min-h-0 flex-1 flex-col"
        :ui="{
          root: 'flex min-h-0 flex-1 flex-col',
          list: 'shrink-0',
          content: 'min-h-0 flex-1 overflow-hidden',
        }"
      >
        <template #variables>
          <div class="flex h-full flex-col gap-3 overflow-auto py-3">
            <InfoPopover label="About variables">
              <ul>
                <li>Typed knobs.</li>
                <li>Assign values on a parameter object in the tree.</li>
              </ul>
            </InfoPopover>
            <div class="flex justify-end gap-2">
              <SearchInput v-model="variableSearch" class="w-56" />
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-plus"
                label="New"
                @click="openVar(null)"
              />
            </div>
            <UTable
              :data="filteredVariables"
              :columns="[
                { id: 'actions', header: '' },
                { accessorKey: 'name', header: 'Name' },
                { accessorKey: 'type', header: 'Type' },
                { accessorKey: 'required', header: 'Required' },
                { accessorKey: 'secret', header: 'Secret' },
                { accessorKey: 'description', header: 'Description' },
              ]"
              :empty="variableEmpty"
            >
              <template #required-cell="{ row }">{{ row.original.required ? 'yes' : '' }}</template>
              <template #secret-cell="{ row }">{{ row.original.secret ? 'yes' : '' }}</template>
              <template #actions-cell="{ row }">
                <UButton
                  icon="i-lucide-pencil"
                  variant="outline"
                  size="sm"
                  @click="openVar(row.original)"
                />
              </template>
            </UTable>
          </div>
        </template>
        <template #types>
          <div class="flex h-full flex-col gap-3 overflow-auto py-3">
            <InfoPopover label="About service definitions">
              <ul>
                <li>What a service consists of: bandwidth, interfaces, VLAN, prefixes.</li>
                <li>This does not create a customer service.</li>
                <li>CLI for a definition is under CLI objects.</li>
              </ul>
            </InfoPopover>
            <div class="flex justify-end gap-2">
              <SearchInput v-model="typeSearch" class="w-56" />
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-plus"
                label="New"
                @click="openType(null)"
              />
            </div>
            <UTable
              :data="filteredTypes"
              :columns="[
                { id: 'actions', header: '' },
                { accessorKey: 'name', header: 'Name' },
                { accessorKey: 'description', header: 'Description' },
                { accessorKey: 'sync_source', header: 'Sync source' },
                { accessorKey: 'netbox_type', header: 'NetBox type' },
              ]"
              :empty="typeEmpty"
            >
              <template #actions-cell="{ row }">
                <UButton
                  icon="i-lucide-pencil"
                  variant="outline"
                  size="sm"
                  @click="openType(row.original)"
                />
              </template>
            </UTable>
          </div>
        </template>
        <template #cli>
          <div class="flex h-full min-h-0 flex-col gap-3 overflow-hidden py-3 lg:flex-row">
            <div class="flex min-h-0 w-full shrink-0 flex-col gap-3 overflow-auto lg:w-96">
              <InfoPopover label="About CLI objects">
                <ul>
                  <li>One object per service type and platform.</li>
                  <li>A push looks up the definition and the device platform.</li>
                  <li>These are not children of a device or an interface.</li>
                  <li>
                    Peering templates for prefix lists, route maps, edge ACLs, and BGP are listed
                    here too.
                  </li>
                  <li>
                    Those are not service definitions. Saving one does not attach a service type.
                  </li>
                </ul>
              </InfoPopover>
              <div class="flex justify-end gap-2">
                <SearchInput v-model="cliSearch" class="w-56" />
                <UButton
                  v-if="authStore.canWrite"
                  icon="i-lucide-plus"
                  label="New"
                  @click="openCatalogCLICreate"
                />
              </div>
              <UTable
                :data="filteredCLIs"
                :columns="[
                  { id: 'actions', header: '' },
                  { accessorKey: 'type_name', header: 'Type' },
                  { accessorKey: 'platform', header: 'Platform' },
                  { accessorKey: 'name', header: 'Name' },
                ]"
                :empty="cliEmpty"
              >
                <template #actions-cell="{ row }">
                  <UButton
                    icon="i-lucide-pencil"
                    variant="outline"
                    size="sm"
                    @click="selectCatalogCLI(row.original)"
                  />
                </template>
              </UTable>
            </div>
            <div class="flex min-h-80 min-w-0 flex-1 flex-col overflow-hidden lg:min-h-0">
              <ConfigNodeInspector
                v-if="catalogCLI"
                class="min-h-0 flex-1 overflow-auto"
                :selected="catalogCLI"
                :assignments="catalogAssignments"
                :variables="variables"
                :service-types="serviceTypes"
                :macros="macros"
                :can-write="authStore.canWrite"
                :cli-role="catalogCLI.service_type_id ? 'translation' : 'baseline'"
                @saved="onCatalogInspectorSaved"
              />
              <p v-else class="text-muted-color text-sm m-0">Select a CLI object, or add one.</p>
              <div
                v-if="catalogCLI && authStore.canWrite"
                class="shrink-0 border-t border-default pt-3"
              >
                <UButton label="Delete" color="error" :loading="saving" @click="deleteCatalogCLI" />
              </div>
            </div>
          </div>
        </template>
        <template #macros>
          <div class="flex h-full flex-col gap-3 overflow-auto py-3">
            <InfoPopover label="About macros">
              <ul>
                <li>Reusable snippets.</li>
                <li>
                  Insert one from a CLI feature with <code v-pre>{{ include "name" }}</code
                  >.
                </li>
              </ul>
            </InfoPopover>
            <div class="flex justify-end gap-2">
              <SearchInput v-model="macroSearch" class="w-56" />
              <UButton
                v-if="authStore.canWrite"
                icon="i-lucide-plus"
                label="New"
                @click="openMacro(null)"
              />
            </div>
            <UTable
              :data="filteredMacros"
              :columns="[
                { id: 'actions', header: '' },
                { accessorKey: 'name', header: 'Name' },
              ]"
              :empty="macroEmpty"
            >
              <template #actions-cell="{ row }">
                <UButton
                  icon="i-lucide-pencil"
                  variant="outline"
                  size="sm"
                  @click="openMacro(row.original)"
                />
              </template>
            </UTable>
          </div>
        </template>
      </UTabs>
    </template>
  </UModal>

  <div
    v-if="menu.open && menuItems.length"
    class="ipam-context-menu"
    :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
    @click.stop
  >
    <template v-for="(item, i) in menuItems" :key="i">
      <hr v-if="item.id.startsWith('sep')" />
      <button v-else :class="{ danger: item.danger }" type="button" @click="runMenu(item.id)">
        {{ item.label }}
      </button>
    </template>
  </div>

  <FormModal
    :open="dialog === 'rename'"
    :source="form"
    :title="`Rename ${renameKindLabels[form.kind] || 'item'}`"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Name</label>
      <UInput v-model="form.name" autofocus @keydown.enter.prevent="saveDialog" />
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Rename" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <UModal
    v-model:open="previewOpen"
    :dismissible="false"
    title="Rendered config"
    :ui="{
      overlay: 'bg-elevated/80',
      content: 'w-[90vw] h-[90vh] sm:max-w-none flex flex-col',
      body: 'flex flex-1 min-h-0 flex-col overflow-hidden',
    }"
  >
    <template #body>
      <textarea
        readonly
        class="h-full min-h-0 w-full resize-none rounded-md border border-default bg-muted p-3 font-mono text-sm"
        :value="previewText || 'No rendered output.'"
      />
    </template>
    <template #footer>
      <UButton label="Close" variant="ghost" @click="previewOpen = false" />
    </template>
  </UModal>

  <FormModal
    :open="dialog === 'folder'"
    :source="form"
    :title="orgKindTitles[form.kind] || 'Folder'"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Name</label>
      <UInput v-model="form.name" autofocus />
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'parameter'"
    :source="form"
    title="Parameter object"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Name</label>
      <UInput v-model="form.name" autofocus placeholder="parameters" />
      <p class="text-muted-color text-sm mt-2 m-0">
        Assignments on this node apply to its parent and that parent's descendants.
      </p>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'resource'"
    :source="form"
    title="Resource"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Name</label>
      <UInput v-model="form.name" autofocus placeholder="peering-v4" />
      <p class="text-muted-color text-sm mt-2 m-0">
        Named CIDR pool. Prefix fields look up this name on the interface → device → ancestor chain.
      </p>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'cli'"
    :source="form"
    :title="form.catalog ? 'Translation CLI object' : 'CLI object'"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div class="flex flex-col gap-3">
        <div v-if="form.catalog">
          <label class="block font-bold mb-2">Service type</label>
          <USelectMenu
            v-model="form.service_type_id"
            :items="serviceTypes.map((t) => ({ label: t.name, value: t.id }))"
            value-key="value"
            label-key="label"
            placeholder="Service type"
            class="w-full"
          />
          <div class="mt-2">
            <InfoPopover label="About this CLI object">
              <ul>
                <li>Looked up by this type and the platform when a service is pushed.</li>
              </ul>
            </InfoPopover>
          </div>
        </div>
        <div v-else>
          <InfoPopover label="About baseline CLI">
            <ul>
              <li>Applies to devices under this node.</li>
              <li>Service translation CLI is added in Catalog.</li>
            </ul>
          </InfoPopover>
        </div>
        <div>
          <label class="block font-bold mb-2">Name</label>
          <UInput v-model="form.name" autofocus :placeholder="form.catalog ? 'eos' : ''" />
        </div>
        <div>
          <label class="block font-bold mb-2">Platform</label>
          <USelectMenu
            v-model="form.platform"
            :items="platformOptions"
            value-key="value"
            label-key="label"
            class="w-full"
          />
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'device'"
    :source="{ attachDeviceId }"
    title="Attach device"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Device</label>
      <USelectMenu
        v-model="attachDeviceId"
        :items="deviceOptions"
        value-key="value"
        label-key="label"
        placeholder="Select device"
      />
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Attach" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'create-service'"
    :source="form"
    title="Create service instance"
    :ui="{ content: 'sm:max-w-2xl' }"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div v-if="createStep === 'pick'" class="flex flex-col gap-3">
        <InfoPopover label="About creating a service">
          <ul>
            <li>Pick a definition.</li>
            <li>Commercial inventory stays on Services.</li>
          </ul>
        </InfoPopover>
        <p v-if="!serviceTypes.length" class="text-muted-color text-sm m-0">
          No definitions yet. Add them under Catalog → Service definitions.
        </p>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <button
            v-for="t in serviceTypes"
            :key="t.id"
            type="button"
            class="rounded-md ring ring-default p-3 text-left hover:bg-elevated"
            @click="pickCreateDefinition(t)"
          >
            <div class="font-bold">{{ t.name }}</div>
            <div class="text-sm text-muted-color">{{ t.description }}</div>
            <div class="flex flex-wrap gap-1 mt-2">
              <img
                v-for="ct in (t.connection_types ?? []).filter((c) => c.has_image && c.image_url)"
                :key="ct.id"
                :src="ct.image_url"
                alt=""
                class="h-8 w-10 object-contain"
              />
            </div>
          </button>
        </div>
      </div>
      <div v-else class="flex flex-col gap-3">
        <div class="flex items-center justify-between">
          <div>
            <div class="font-bold">{{ createDefinition?.name }}</div>
            <div class="text-sm text-muted-color">{{ createDefinition?.description }}</div>
          </div>
          <UButton
            label="Change definition"
            variant="ghost"
            size="sm"
            @click="createStep = 'pick'"
          />
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block font-bold mb-2">Category</label>
            <USelectMenu
              v-model="form.category"
              :items="categoryOptions"
              value-key="value"
              label-key="label"
              class="w-full"
            />
          </div>
          <div>
            <label class="block font-bold mb-2">Company</label>
            <USelectMenu
              v-model="form.company"
              :items="customerOptions"
              value-key="value"
              label-key="label"
              placeholder="Optional"
              class="w-full"
            />
          </div>
        </div>
        <InfoPopover label="About the service row">
          <ul>
            <li>Pick a commercial service ID to realize that row.</li>
            <li>Otherwise a new technical row is created.</li>
          </ul>
        </InfoPopover>
        <p v-if="form.from_interface" class="text-muted-color text-sm m-0">
          The first interface is pre-filled from the selected tree node.
        </p>
        <ServiceInstanceForm
          v-if="createDefinition"
          v-model:fields="createFields"
          v-model:connection-type-id="createConnectionTypeId"
          v-model:endpoints="createEndpoints"
          :definition="createDefinition"
          :submitted="createSubmitted"
        />
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton
          v-if="createStep === 'form'"
          label="Create"
          :loading="saving"
          @click="saveDialog"
        />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'attach-service'"
    :source="{ attachServiceId }"
    title="Attach existing service"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <label class="block font-bold mb-2">Service</label>
      <USelectMenu
        v-model="attachServiceId"
        :items="attachServiceOptions"
        value-key="value"
        label-key="label"
        placeholder="Select a CN/CI service"
      />
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Attach" :loading="saving" @click="saveDialog" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'assign'"
    :source="form"
    :title="form.id ? 'Edit assignment' : 'Assignment'"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div class="flex flex-col gap-3">
        <div>
          <label class="block font-bold mb-2">Variable</label>
          <USelectMenu
            v-model="form.variable_def_id"
            :items="variables.map((v) => ({ label: v.name, value: v.id }))"
            value-key="value"
            label-key="label"
            placeholder="Select variable"
            :disabled="!!form.id"
            class="w-full"
          />
        </div>
        <div v-if="assignDef?.type === 'bool'">
          <label class="flex items-center gap-2"><USwitch v-model="form.value_bool" /> Value</label>
        </div>
        <div v-else-if="assignDef?.type === 'int' || assignDef?.type === 'vlan'">
          <label class="block font-bold mb-2">Value</label>
          <UInputNumber v-model="form.value_number" class="w-full" />
        </div>
        <div v-else-if="assignDef?.type === 'enum' && assignEnumOptions.length">
          <label class="block font-bold mb-2">Value</label>
          <USelectMenu
            v-model="form.value_text"
            :items="assignEnumOptions"
            value-key="value"
            label-key="label"
            class="w-full"
          />
        </div>
        <div v-else-if="assignDef?.type === 'list' || assignDef?.type === 'map'">
          <label class="block font-bold mb-2">Value (JSON)</label>
          <UTextarea
            v-model="form.value_text"
            :rows="4"
            class="w-full font-mono text-sm"
            :placeholder="assignDef?.type === 'list' ? '[1, 2]' : '{&quot;key&quot;:1}'"
          />
        </div>
        <div v-else>
          <label class="block font-bold mb-2">Value</label>
          <UInput
            v-model="form.value_text"
            :placeholder="
              assignDef?.secret || assignDef?.type === 'secret' ? 'unchanged if ***' : 'value'
            "
          />
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="form.id && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="saving"
          @click="deleteEditedAssignment"
        />
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveAssign" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'variable'"
    :source="form"
    title="Variable"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div class="flex flex-col gap-3">
        <UAlert v-if="formError" color="error" variant="subtle" :title="formError" />
        <div>
          <label class="block font-bold mb-2">Name</label>
          <UInput v-model="form.name" autofocus @keydown.enter.prevent="saveVariable" />
        </div>
        <div>
          <label class="block font-bold mb-2">Type</label>
          <USelect
            v-model="form.type"
            :items="varTypeOptions"
            value-key="value"
            label-key="label"
            class="w-full"
          />
        </div>
        <div>
          <label class="block font-bold mb-2">Description</label>
          <UInput v-model="form.description" />
        </div>
        <div class="flex gap-4">
          <label class="flex items-center gap-2"
            ><USwitch v-model="form.required" /> Required</label
          >
          <label class="flex items-center gap-2"><USwitch v-model="form.secret" /> Secret</label>
        </div>
        <div>
          <label class="block font-bold mb-2">Default</label>
          <UInput
            v-model="form.default_text"
            :placeholder="form.secret || form.type === 'secret' ? 'unchanged' : 'optional'"
          />
        </div>
        <div>
          <label class="block font-bold mb-2">Constraints (JSON, optional)</label>
          <p class="text-muted-color text-sm mb-1">{{ constraintsHint }}</p>
          <UTextarea
            v-model="form.constraints_text"
            :rows="3"
            class="w-full"
            :placeholder="constraintsPlaceholder"
          />
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="form.id && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="saving"
          @click="deleteEditedVariable"
        />
        <UButton label="Cancel" variant="ghost" type="button" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" type="button" @click="saveVariable" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'type'"
    :source="form"
    title="Service definition"
    :ui="{ content: 'sm:max-w-3xl max-h-[90vh]' }"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div class="flex flex-col gap-4">
        <div>
          <label class="block font-bold mb-2">Name</label>
          <UInput v-model="form.name" />
        </div>
        <div>
          <label class="block font-bold mb-2">Description</label>
          <UInput v-model="form.description" />
        </div>
        <div>
          <label class="block font-bold mb-2">Device-sync source</label>
          <USelectMenu
            v-model="form.sync_source"
            :items="syncSourceOptions"
            value-key="value"
            label-key="label"
            class="w-full"
          />
        </div>
        <div>
          <label class="block font-bold mb-2">NetBox type</label>
          <USelectMenu
            v-model="form.netbox_type"
            :items="netboxTypeOptions"
            value-key="value"
            label-key="label"
            class="w-full"
          />
        </div>
        <ServiceTypeFieldEditor v-if="form.schema" v-model="form.schema" title="Service fields" />
        <div v-if="form.interfaces" class="flex flex-col gap-2">
          <label class="block font-bold m-0">Interfaces</label>
          <p class="text-muted-color text-sm m-0">Max 0 means unlimited.</p>
          <div class="grid grid-cols-2 gap-2">
            <div>
              <label class="block font-bold mb-1 text-sm">Min</label>
              <UInput v-model="form.interfaces.min" type="number" class="w-full" />
            </div>
            <div>
              <label class="block font-bold mb-1 text-sm">Max</label>
              <UInput v-model="form.interfaces.max" type="number" class="w-full" />
            </div>
          </div>
          <label class="flex items-center gap-2 text-sm">
            <UCheckbox v-model="form.interfaces.unique" />
            Unique device + interface
          </label>
          <ServiceTypeFieldEditor v-model="form.interfaces.fields" title="Per-interface fields" />
        </div>
        <div class="flex flex-col gap-2">
          <div class="flex items-center justify-between">
            <label class="block font-bold m-0">Connection types</label>
            <UButton
              icon="i-lucide-plus"
              size="xs"
              variant="outline"
              label="Add"
              @click="addConnectionType"
            />
          </div>
          <p class="text-muted-color text-sm m-0">PNG or WebP, max 512KiB.</p>
          <div
            v-for="(ct, i) in form.connection_types ?? []"
            :key="ct.id || i"
            class="rounded-md ring ring-default p-3 flex flex-col gap-2"
          >
            <div class="flex gap-2 items-start">
              <div class="flex-1 min-w-0">
                <label class="block font-bold mb-1 text-sm">Name</label>
                <UInput v-model="ct.name" class="w-full" />
              </div>
              <UButton
                icon="i-lucide-trash-2"
                variant="ghost"
                color="error"
                size="sm"
                class="mt-6"
                @click="removeConnectionType(i)"
              />
            </div>
            <div class="flex items-center gap-3">
              <img
                v-if="ct.preview"
                :src="ct.preview"
                alt=""
                class="size-16 object-contain rounded-md ring ring-default bg-default"
              />
              <label class="text-sm">
                <input
                  type="file"
                  accept="image/png,image/webp"
                  class="text-sm"
                  @change="onConnectionImage(ct, $event)"
                />
              </label>
              <UButton
                v-if="ct.preview || ct.has_image"
                size="xs"
                variant="ghost"
                label="Clear image"
                @click="clearConnectionImage(ct)"
              />
            </div>
          </div>
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="form.id && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="saving"
          @click="deleteEditedType"
        />
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveType" />
      </div>
    </template>
  </FormModal>

  <FormModal
    :open="dialog === 'macro'"
    :source="form"
    title="Macro"
    :ui="{
      content: 'w-[90vw] h-[90vh] sm:max-w-none flex flex-col bg-default',
      body: 'flex flex-1 min-h-0 flex-col overflow-hidden bg-default',
      footer: 'bg-default',
      header: 'bg-default',
    }"
    @update:open="(v) => !v && (dialog = null)"
  >
    <template #body>
      <div class="flex h-full min-h-0 flex-col gap-3">
        <div class="shrink-0">
          <label class="mb-2 block font-bold">Name</label>
          <UInput v-model="form.name" class="w-full" />
        </div>
        <div class="flex min-h-0 flex-1 flex-col">
          <GoTemplateEditor
            v-if="dialog === 'macro'"
            v-model="form.body"
            class="h-full min-h-0"
            :schema="macroSchema"
            :placeholder="macroBodyPlaceholder"
            @apply="saveMacro"
          />
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="form.id && authStore.canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="saving"
          @click="deleteEditedMacro"
        />
        <UButton label="Cancel" variant="ghost" class="ms-auto" @click="close" />
        <UButton label="Save" :loading="saving" @click="saveMacro" />
      </div>
    </template>
  </FormModal>

  <DeviceDetailDialog
    v-model:open="deviceDetailOpen"
    :device-id="deviceDetailId"
    @changed="onDeviceDetailChanged"
  />

  <DeviceCreateWizard
    v-model:open="createDeviceOpen"
    :initial-site-id="createDeviceSiteId"
    @created="onDeviceCreated"
  />
</template>
