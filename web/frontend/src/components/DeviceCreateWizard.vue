<script setup>
import { useToast } from '@nuxt/ui/composables'
import { computed, ref, watch } from 'vue'
import { createDevice } from '@/api/devices'
import {
  getDeviceRoles,
  getDeviceTypeInterfaces,
  getDeviceTypes,
  getManufacturers,
  getPlatforms,
} from '@/api/dcim'
import { getSite, getSites } from '@/api/sites'
import FormModal from '@/components/FormModal.vue'
import IpamAddressPicker from '@/components/IpamAddressPicker.vue'
import SiteSelector from '@/components/SiteSelector.vue'
import { useAuthStore } from '@/stores/auth'
import { inlineField } from '@/utils/form'
import { compareInterfaceName } from '@/utils/interfaceNames'

defineOptions({ name: 'DeviceCreateWizard' })

const props = defineProps({
  initialSiteId: { type: Number, default: 0 },
})

const open = defineModel('open', { type: Boolean })
const emit = defineEmits(['created'])

const toast = useToast()
const authStore = useAuthStore()

const step = ref(0)
const saving = ref(false)
const primaryWarn = ref(false)
const siteSelectorVisible = ref(false)
const addrPickerOpen = ref(false)
const addrTarget = ref(null)

const manufacturers = ref([])
const deviceTypes = ref([])
const platforms = ref([])
const roles = ref([])
const sites = ref([])
const manufacturerId = ref(undefined)
const selectedSite = ref(null)
const interfaces = ref([])

function emptyForm() {
  return {
    name: '',
    device_type_id: undefined,
    platform_id: 0,
    site: '',
    site_id: 0,
    role: 0,
    status: 'active',
    comments: '',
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
    optical_kind: 'none',
    create_in_netbox: authStore.netboxEnabled,
  }
}

const form = ref(emptyForm())
const snapshot = computed(() => ({
  step: step.value,
  manufacturerId: manufacturerId.value,
  form: form.value,
  interfaces: interfaces.value,
}))

const stepTitle = computed(() => {
  if (step.value === 0) return 'New device — type'
  if (step.value === 1) return 'New device — details'
  return 'New device — interfaces'
})

const manufacturerItems = computed(() =>
  manufacturers.value
    .map((m) => ({ label: m.name, value: m.id }))
    .sort((a, b) =>
      (a.label || '').localeCompare(b.label || '', undefined, { sensitivity: 'base' }),
    ),
)
const deviceTypeItems = computed(() =>
  deviceTypes.value
    .filter((dt) => !manufacturerId.value || dt.manufacturer_id === manufacturerId.value)
    .map((dt) => ({
      label: `${dt.model}${dt.vm ? ' (VM)' : ''}`,
      value: dt.id,
    })),
)
const platformItems = computed(() => [
  { label: 'None', value: 0 },
  ...platforms.value.map((p) => ({ label: `${p.name} (${p.slug})`, value: p.id })),
])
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

function sameId(a, b) {
  if (a == null || a === '' || b == null || b === '') return false
  return Number(a) === Number(b)
}

function findType(id) {
  return deviceTypes.value.find((dt) => sameId(dt.id, id))
}

const selectedType = computed(() => findType(form.value.device_type_id))
function roleName(value) {
  if (value == null || value === '' || value === 0) return ''
  return String(value).trim()
}

const roleItems = computed(() => {
  const items = [{ label: 'None', value: 0 }]
  const seen = new Set()
  const sorted = roles.value.slice().sort((a, b) => a.name.localeCompare(b.name))
  for (const role of sorted) {
    const name = (role.name || '').trim()
    if (!name || seen.has(name.toLowerCase())) continue
    seen.add(name.toLowerCase())
    items.push({ label: name, value: name })
  }
  const current = roleName(form.value.role)
  if (current && !seen.has(current.toLowerCase())) {
    items.push({ label: current, value: current })
  }
  return items
})
const selectedTypeLabel = computed(() => {
  const dt = selectedType.value
  if (!dt) return ''
  const mfr = manufacturers.value.find((m) => m.id === dt.manufacturer_id)
  return `${mfr?.name || ''} ${dt.model}`.trim()
})
const netboxTypeOk = computed(() => form.value.vm || !!selectedType.value?.netbox_id)
const netboxHelp = computed(() => {
  if (!authStore.netboxEnabled) return ''
  if (!form.value.vm && selectedType.value && !selectedType.value.netbox_id) {
    return 'This device type exists only in Factum.'
  }
  return 'Site and role are required on the next step. A platform, when filled in, must exist in NetBox too.'
})
const startOnBootItems = [
  { label: 'Off', value: 'off' },
  { label: 'On', value: 'on' },
  { label: 'Last state', value: 'laststate' },
]

function formatCoord(v) {
  if (v == null || v === '' || Number(v) === 0) return ''
  const n = Number(v)
  return Number.isFinite(n) ? String(n) : ''
}

function reset() {
  step.value = 0
  saving.value = false
  primaryWarn.value = false
  manufacturerId.value = undefined
  selectedSite.value = null
  interfaces.value = []
  addrTarget.value = null
  form.value = emptyForm()
}

function loadCatalog() {
  Promise.all([getManufacturers(), getDeviceTypes(), getPlatforms(), getSites(), getDeviceRoles()])
    .then(([mfrs, types, plats, siteRows, roleRows]) => {
      manufacturers.value = mfrs ?? []
      deviceTypes.value = types ?? []
      platforms.value = plats ?? []
      sites.value = siteRows ?? []
      roles.value = roleRows ?? []
      applyTypeDefaults()
      if (props.initialSiteId) applySiteId(props.initialSiteId)
    })
    .catch(() => {})
}

function applySiteId(id) {
  if (!id) return
  const cached = sites.value.find((s) => s.id === id)
  if (cached) {
    onSiteSelected(cached)
    return
  }
  getSite(id)
    .then((row) => onSiteSelected(row))
    .catch(() => {})
}

function onSiteSelected(site) {
  if (!site) {
    form.value.site = ''
    form.value.site_id = 0
    selectedSite.value = null
    return
  }
  form.value.site = site.name || ''
  form.value.site_id = site.id || 0
  const cached = site.id && sites.value.find((s) => s.id === site.id)
  selectedSite.value = cached || site
  if (site.id && !cached) sites.value = [...sites.value, site]
}

watch(manufacturerId, () => {
  const dt = selectedType.value
  if (dt && dt.manufacturer_id !== manufacturerId.value) {
    form.value.device_type_id = undefined
  }
})

function applyTypeDefaults() {
  if (form.value.vm) return
  const dt = findType(form.value.device_type_id)
  if (!dt) {
    form.value.create_in_netbox = !!authStore.netboxEnabled
    return
  }
  form.value.platform_id = dt.platform_id || 0
  form.value.create_in_netbox = !!authStore.netboxEnabled && !!dt.netbox_id
}

watch(() => form.value.device_type_id, applyTypeDefaults)

watch(
  () => form.value.vm,
  (vm) => {
    if (vm) {
      manufacturerId.value = undefined
      form.value.device_type_id = undefined
      if (authStore.netboxEnabled) form.value.create_in_netbox = true
      return
    }
    if (authStore.netboxEnabled && selectedType.value?.netbox_id) {
      form.value.create_in_netbox = true
    }
  },
)

function optionalCount(value) {
  if (value == null || value === '') return 0
  const n = Number(value)
  return Number.isFinite(n) ? n : 0
}

function vmResourcesOk() {
  if (!form.value.vm) return true
  const checks = [
    ['vCPUs', form.value.vcpus],
    ['Memory', form.value.memory],
    ['Disk', form.value.disk],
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

watch(open, (isOpen) => {
  if (!isOpen) return
  reset()
  loadCatalog()
})

function nextFromType() {
  if (form.value.vm) {
    step.value = 1
    return
  }
  if (!manufacturerId.value || !form.value.device_type_id) {
    toast.add({ color: 'error', title: 'Choose a manufacturer and a device type' })
    return
  }
  step.value = 1
}

function netboxSiteOk() {
  const site = selectedSite.value
  return !!(site && site.netbox_kind === 'site' && site.netbox_id)
}

function nextFromDetails() {
  if (!form.value.name.trim()) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  if (!vmResourcesOk()) return
  if (form.value.create_in_netbox) {
    if (!netboxSiteOk()) {
      toast.add({ color: 'error', title: 'Pick a site that exists in NetBox' })
      return
    }
    if (!roleName(form.value.role)) {
      toast.add({ color: 'error', title: 'Role is required' })
      return
    }
  }
  step.value = 2
  loadInterfaces()
}

function loadInterfaces() {
  const id = form.value.device_type_id
  if (!id) {
    interfaces.value = []
    return
  }
  const previous = new Map(interfaces.value.map((row) => [row.name, row.addresses]))
  getDeviceTypeInterfaces(id)
    .then((rows) => {
      const list = (rows ?? []).slice().sort((a, b) => compareInterfaceName(a.name, b.name))
      interfaces.value = list.map((row) => ({
        name: row.name,
        type: row.type || '',
        description: row.description || '',
        addresses: previous.get(row.name) || [],
      }))
    })
    .catch(() => {
      interfaces.value = []
      toast.add({ color: 'error', title: 'Could not load interfaces' })
    })
}

function openAssign(row) {
  addrTarget.value = row
  addrPickerOpen.value = true
}

function onPickAddr(sel) {
  const row = addrTarget.value
  if (!row || !sel?.address) return
  if (row.addresses.some((a) => a.address === sel.address)) return
  row.addresses.push({
    address: sel.address,
    vrf: sel.vrf || '',
    prefix_id: sel.prefix_id || 0,
    primary: false,
  })
}

function removeAddress(row, addr) {
  row.addresses = row.addresses.filter((a) => a !== addr)
}

function isV4(address) {
  return !String(address || '').includes(':')
}

function setPrimary(addr, on) {
  if (!on) {
    addr.primary = false
    return
  }
  const v4 = isV4(addr.address)
  for (const row of interfaces.value) {
    for (const other of row.addresses) {
      if (isV4(other.address) === v4) other.primary = false
    }
  }
  addr.primary = true
}

function hasPrimary() {
  return interfaces.value.some((row) => row.addresses.some((a) => a.primary))
}

function netboxReady() {
  if (!form.value.create_in_netbox) return true
  if (!netboxTypeOk.value) {
    toast.add({ color: 'error', title: 'This device type cannot be created in NetBox' })
    return false
  }
  if (!netboxSiteOk()) {
    toast.add({ color: 'error', title: 'Pick a site that exists in NetBox' })
    return false
  }
  if (form.value.platform_id) {
    const plat = platforms.value.find((p) => p.id === form.value.platform_id)
    if (plat && !plat.netbox_id) {
      toast.add({ color: 'error', title: 'Platform is not in NetBox' })
      return false
    }
  }
  const chosenRole = roleName(form.value.role).toLowerCase()
  if (!chosenRole) {
    toast.add({ color: 'error', title: 'Role is required' })
    return false
  }
  const role = roles.value.find((r) => r.name.toLowerCase() === chosenRole && r.netbox_id)
  if (!role) {
    toast.add({ color: 'error', title: 'Role is not in NetBox' })
    return false
  }
  return true
}

function requestCreate() {
  if (!form.value.name.trim()) {
    toast.add({ color: 'error', title: 'Name is required' })
    step.value = 1
    return
  }
  if (!vmResourcesOk()) {
    step.value = 1
    return
  }
  if (!netboxReady()) return
  if (!hasPrimary()) {
    primaryWarn.value = true
    return
  }
  submit()
}

function continueWithoutPrimary() {
  primaryWarn.value = false
  submit()
}

function devicePayload() {
  const f = form.value
  return {
    name: f.name.trim(),
    device_type_id: f.vm ? 0 : f.device_type_id,
    platform_id: f.platform_id || 0,
    site_id: f.site_id || 0,
    site: f.site.trim(),
    role: roleName(f.role),
    status: f.status,
    comments: f.comments.trim(),
    enabled: !!f.enabled,
    vm: !!f.vm,
    start_on_boot: f.vm ? f.start_on_boot || 'off' : '',
    vcpus: f.vm ? optionalCount(f.vcpus) : 0,
    memory: f.vm ? Math.round(optionalCount(f.memory)) : 0,
    disk: f.vm ? Math.round(optionalCount(f.disk)) : 0,
    cf_location: f.cf_location.trim(),
    cf_monitor_icinga: !!f.cf_monitor_icinga,
    cf_monitor_librenms: !!f.cf_monitor_librenms,
    cf_monitor_grafana: !!f.cf_monitor_grafana,
    cf_backup_oxidized: !!f.cf_backup_oxidized,
    cf_alarm_interfaces: !!f.cf_alarm_interfaces,
    optical_kind: !f.optical_kind || f.optical_kind === 'none' ? '' : f.optical_kind,
    create_in_netbox: !!f.create_in_netbox,
    interfaces: interfaces.value
      .filter((row) => row.addresses.length)
      .map((row) => ({
        name: row.name,
        type: row.type,
        addresses: row.addresses.map((a) => ({
          address: a.address,
          vrf: a.vrf,
          prefix_id: a.prefix_id || 0,
          primary: !!a.primary,
        })),
      })),
  }
}

function submit() {
  saving.value = true
  createDevice(devicePayload())
    .then((device) => {
      open.value = false
      emit('created', device)
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Create failed',
        description: err?.response?.data?.error,
      })
    })
    .finally(() => {
      saving.value = false
    })
}
</script>

<template>
  <FormModal
    v-model:open="open"
    :source="snapshot"
    :title="stepTitle"
    :ui="{ content: 'sm:max-w-5xl' }"
  >
    <template #body>
      <div class="mb-4 flex gap-2 text-sm">
        <span :class="step === 0 ? 'font-medium' : 'text-muted-color'">1. Type</span>
        <span class="text-muted-color">/</span>
        <span :class="step === 1 ? 'font-medium' : 'text-muted-color'">2. Device</span>
        <span class="text-muted-color">/</span>
        <span :class="step === 2 ? 'font-medium' : 'text-muted-color'">3. Interfaces</span>
      </div>

      <div v-if="step === 0" class="flex flex-col gap-4">
        <UFormField v-if="authStore.netboxEnabled" :help="netboxHelp">
          <UCheckbox
            v-model="form.create_in_netbox"
            label="Also create in NetBox"
            :disabled="!netboxTypeOk"
          />
        </UFormField>
        <UFormField label="VM" :ui="inlineField">
          <USwitch v-model="form.vm" />
        </UFormField>
        <template v-if="!form.vm">
          <UFormField label="Manufacturer" :ui="inlineField">
            <USelect v-model="manufacturerId" :items="manufacturerItems" class="w-full" />
          </UFormField>
          <UFormField label="Device type" :ui="inlineField">
            <USelect v-model="form.device_type_id" :items="deviceTypeItems" class="w-full" />
          </UFormField>
        </template>
      </div>

      <div v-else-if="step === 1" class="flex flex-col gap-4">
        <section class="flex flex-col gap-4">
          <h6 class="m-0">{{ form.vm ? 'Virtual machine' : 'Device' }}</h6>
          <UFormField v-if="!form.vm" label="Device type" :ui="inlineField">
            <div class="pt-1.5 text-sm">{{ selectedTypeLabel }}</div>
          </UFormField>
          <template v-else>
            <UFormField label="Start on boot" :ui="inlineField">
              <USelect v-model="form.start_on_boot" :items="startOnBootItems" class="w-full" />
            </UFormField>
            <UFormField label="vCPUs" :ui="inlineField">
              <UInput v-model="form.vcpus" type="number" min="0" step="0.01" class="w-full" />
            </UFormField>
            <UFormField label="Memory (MB)" :ui="inlineField">
              <UInput v-model="form.memory" type="number" min="0" step="1" class="w-full" />
            </UFormField>
            <UFormField label="Disk (MB)" :ui="inlineField">
              <UInput v-model="form.disk" type="number" min="0" step="1" class="w-full" />
            </UFormField>
          </template>
        </section>
        <UFormField label="Name" :ui="inlineField" required>
          <UInput v-model="form.name" class="w-full" autofocus />
        </UFormField>
        <UFormField label="Platform" :ui="inlineField">
          <USelect v-model="form.platform_id" :items="platformItems" class="w-full" />
        </UFormField>
        <UFormField label="Site" :ui="inlineField" :required="form.create_in_netbox">
          <div class="flex items-center gap-2">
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
              <span v-else class="text-muted-color">No site</span>
            </div>
            <UButton
              icon="i-lucide-map-pin"
              label="Browse"
              variant="outline"
              color="neutral"
              @click="siteSelectorVisible = true"
            />
            <UButton
              v-if="selectedSite"
              label="Clear"
              variant="ghost"
              color="neutral"
              @click="onSiteSelected(null)"
            />
          </div>
        </UFormField>
        <UFormField label="Role" :ui="inlineField" :required="form.create_in_netbox">
          <USelect v-model="form.role" :items="roleItems" class="w-full" />
        </UFormField>
        <UFormField label="Status" :ui="inlineField">
          <USelect v-model="form.status" :items="statusItems" class="w-full" />
        </UFormField>
        <UFormField label="Location" :ui="inlineField">
          <UInput v-model="form.cf_location" class="w-full" />
        </UFormField>
        <UFormField label="Comments" :ui="inlineField">
          <UTextarea v-model="form.comments" class="w-full" :rows="2" />
        </UFormField>
        <UFormField label="Enabled" :ui="inlineField">
          <USwitch v-model="form.enabled" />
        </UFormField>
        <UFormField label="Optical kind" :ui="inlineField">
          <USelect v-model="form.optical_kind" :items="opticalKindItems" class="w-full" />
        </UFormField>
        <UFormField label="Icinga" :ui="inlineField">
          <USwitch v-model="form.cf_monitor_icinga" />
        </UFormField>
        <UFormField label="LibreNMS" :ui="inlineField">
          <USwitch v-model="form.cf_monitor_librenms" />
        </UFormField>
        <UFormField label="Grafana" :ui="inlineField">
          <USwitch v-model="form.cf_monitor_grafana" />
        </UFormField>
        <UFormField label="Oxidized" :ui="inlineField">
          <USwitch v-model="form.cf_backup_oxidized" />
        </UFormField>
        <UFormField label="Interface alarms" :ui="inlineField">
          <USwitch v-model="form.cf_alarm_interfaces" />
        </UFormField>
      </div>

      <div v-else class="flex flex-col gap-3">
        <p class="text-sm text-muted-color m-0">
          Assign an address on each interface that needs one. Mark one address as the primary.
        </p>
        <div v-if="!authStore.ipamEnabled" class="text-sm text-muted-color">
          Turn on IP address management to assign addresses from the prefix tree.
        </div>
        <div v-else-if="!interfaces.length" class="text-sm text-muted-color">
          {{
            form.vm
              ? 'A virtual machine has no interface templates. Add interfaces after it is created.'
              : 'This device type has no interface templates.'
          }}
        </div>
        <div v-else class="overflow-auto">
          <table class="w-full text-sm">
            <thead>
              <tr class="text-left text-muted-color">
                <th class="py-1 pe-3 font-medium">Interface</th>
                <th class="py-1 pe-3 font-medium">Type</th>
                <th class="py-1 pe-3 font-medium">Addresses</th>
                <th class="py-1 font-medium"></th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="row in interfaces"
                :key="row.name"
                class="border-t border-default align-top"
              >
                <td class="py-2 pe-3 font-mono">{{ row.name }}</td>
                <td class="py-2 pe-3">{{ row.type || '—' }}</td>
                <td class="py-2 pe-3">
                  <div v-if="!row.addresses.length" class="text-muted-color">None</div>
                  <div
                    v-for="addr in row.addresses"
                    :key="addr.address"
                    class="flex items-center gap-2 py-0.5"
                  >
                    <span class="font-mono">{{ addr.address }}</span>
                    <UCheckbox
                      :model-value="addr.primary"
                      label="Primary"
                      @update:model-value="setPrimary(addr, $event)"
                    />
                    <UButton
                      icon="i-lucide-x"
                      size="xs"
                      variant="ghost"
                      color="neutral"
                      aria-label="Remove address"
                      @click="removeAddress(row, addr)"
                    />
                  </div>
                </td>
                <td class="py-2 text-right">
                  <UButton
                    v-if="authStore.ipamEnabled"
                    label="Assign IP"
                    size="xs"
                    variant="outline"
                    icon="i-lucide-network"
                    @click="openAssign(row)"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="step > 0"
          label="Back"
          icon="i-lucide-arrow-left"
          variant="ghost"
          color="neutral"
          @click="step -= 1"
        />
        <UButton label="Cancel" icon="i-lucide-x" variant="ghost" class="ms-auto" @click="close" />
        <UButton v-if="step === 0" label="Next" icon="i-lucide-arrow-right" @click="nextFromType" />
        <UButton
          v-else-if="step === 1"
          label="Next"
          icon="i-lucide-arrow-right"
          @click="nextFromDetails"
        />
        <UButton
          v-else
          label="Create"
          icon="i-lucide-check"
          :loading="saving"
          @click="requestCreate"
        />
      </div>
    </template>
  </FormModal>

  <SiteSelector
    v-model:visible="siteSelectorVisible"
    :selected-name="form.site"
    @select="onSiteSelected"
  />

  <IpamAddressPicker v-model:open="addrPickerOpen" @select="onPickAddr" />

  <UModal
    v-model:open="primaryWarn"
    title="No primary IP address"
    :dismissible="false"
    :ui="{ overlay: 'z-[70]', content: 'z-[70]' }"
  >
    <template #body>
      <p class="text-sm">
        This device has no primary IP address. Continue without one, or go back and mark an address
        as primary.
      </p>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Go back" color="neutral" variant="outline" @click="primaryWarn = false" />
        <UButton label="Continue" @click="continueWithoutPrimary" />
      </div>
    </template>
  </UModal>
</template>
