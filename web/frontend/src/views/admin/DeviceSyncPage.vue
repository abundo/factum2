<script setup>
import PageFormBar from '@/components/PageFormBar.vue'
import { useToast } from '@nuxt/ui/composables'
import { onMounted, ref } from 'vue'
import {
  createDeviceSyncAuth,
  deleteDeviceSyncAuth,
  getDeviceSyncAuthPassword,
  getDeviceSyncAuths,
  updateDeviceSyncAuth,
} from '@/api/deviceSyncAuth'
import PasswordInput from '@/components/PasswordInput.vue'
import SearchInput from '@/components/SearchInput.vue'
import SortableColumnHeader from '@/components/SortableColumnHeader.vue'
import { useConfirm } from '@/composables/useConfirm'
import { useSettings } from '@/composables/useSettings'
import { useSearch, valuesText } from '@/utils/search'

const toast = useToast()
const { confirmDelete } = useConfirm()

const {
  settings,
  loading: settingsLoading,
  saving: settingsSaving,
  save: saveSettings,
} = useSettings()

const auths = ref([])
const loading = ref(true)
const error = ref(null)
const forbidden = ref(false)

const authDialog = ref(false)
const auth = ref({})
const submitted = ref(false)
const saving = ref(false)

const deleting = ref(false)

const sorting = ref([{ id: 'name', desc: false }])
const { search, filtered } = useSearch(auths, (row) => valuesText(row.id, row.name, row.username))

// Ids match models.SyncSource* and the device-sync allow-list. A null
// setting means every source; an empty string means none.
const serviceSources = [
  {
    id: 'eline',
    label: 'ELINE',
    points: [
      'Syncs on-device ELINE services into NetBox as L2VPNs.',
      'The NetBox type comes from the ELINE service type, or EVPL when that mapping is missing.',
      'Off skips new writes. Existing NetBox objects stay.',
    ],
  },
  {
    id: 'elan',
    label: 'ELAN',
    points: [
      'Syncs on-device ELAN services into NetBox as L2VPNs.',
      "Uses the ELAN service type's NetBox type, usually VPLS.",
      'Off skips new writes. Existing NetBox objects stay.',
    ],
  },
  {
    id: 'l3vpn',
    label: 'L3VPN',
    points: [
      'Syncs on-device L3VPN services into NetBox as VRFs.',
      'The L3VPN service type must map sync source l3vpn to NetBox type vrf.',
      'Off skips new writes. Existing NetBox objects stay.',
    ],
  },
]

function saveDeviceSyncSettings() {
  const n = Number(settings.device_sync_workers)
  settings.device_sync_workers = Number.isFinite(n) && n >= 1 ? Math.floor(n) : 8
  saveSettings()
}

function enabledSourceSet() {
  const raw = settings.device_sync_service_sources
  if (raw == null) {
    return new Set(serviceSources.map((s) => s.id))
  }
  return new Set(
    String(raw)
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean),
  )
}

function serviceEnabled(id) {
  return enabledSourceSet().has(id)
}

function setServiceEnabled(id, on) {
  const enabled = enabledSourceSet()
  if (on) {
    enabled.add(id)
  } else {
    enabled.delete(id)
  }
  const ids = serviceSources.filter((s) => enabled.has(s.id)).map((s) => s.id)
  settings.device_sync_service_sources =
    ids.length === serviceSources.length ? null : ids.join('\n')
}

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'id', header: 'ID' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'username', header: 'Username' },
]

function loadDeviceSyncAuths() {
  loading.value = true
  error.value = null
  forbidden.value = false
  getDeviceSyncAuths()
    .then((data) => {
      auths.value = data ?? []
    })
    .catch((err) => {
      if (err.response?.status === 403 || err.response?.status === 401) {
        forbidden.value = true
      } else {
        error.value = 'Failed to load device sync credentials.'
      }
    })
    .finally(() => {
      loading.value = false
    })
}

function openNew() {
  auth.value = {}
  submitted.value = false
  authDialog.value = true
}

// The password field is prefilled with the row's actual current password
// (masked by the Password input's own built-in eye icon, same as a freshly
// typed one) so that icon alone is enough to reveal it - no separate "show
// current" control. If the fetch fails, the field just stays blank, which
// already means "leave unchanged" on save (see saveDeviceSyncAuth).
function editDeviceSyncAuth(row) {
  auth.value = { ...row, password: '' }
  submitted.value = false
  authDialog.value = true
  getDeviceSyncAuthPassword(row.id)
    .then((data) => {
      auth.value.password = data.password
    })
    .catch(() => {
      // Leave blank - saving without changing it still preserves the
      // existing password.
    })
}

function saveDeviceSyncAuth() {
  submitted.value = true

  if (!auth.value.name?.trim()) {
    return
  }

  saving.value = true
  const payload = { ...auth.value }
  if (!payload.password) {
    delete payload.password
  }
  const request = payload.id
    ? updateDeviceSyncAuth(payload.id, payload)
    : createDeviceSyncAuth(payload)

  request
    .then(() => {
      toast.add({
        color: 'success',
        title: 'Successful',
        description: payload.id ? 'Credentials updated' : 'Credentials created',
        duration: 3000,
      })
      authDialog.value = false
      loadDeviceSyncAuths()
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Error',
        description: err.response?.data?.error ?? 'Failed to save credentials.',
        duration: 3000,
      })
    })
    .finally(() => {
      saving.value = false
    })
}

async function performDelete() {
  if (!auth.value?.id) return
  if (!(await confirmDelete(`credentials ${auth.value.name}`))) return
  deleting.value = true
  deleteDeviceSyncAuth(auth.value.id)
    .then(() => {
      toast.add({
        color: 'success',
        title: 'Successful',
        description: 'Credentials deleted',
        duration: 3000,
      })
      authDialog.value = false
      loadDeviceSyncAuths()
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Error',
        description: err.response?.data?.error ?? 'Failed to delete credentials.',
        duration: 3000,
      })
    })
    .finally(() => {
      deleting.value = false
    })
}

onMounted(loadDeviceSyncAuths)
</script>

<template>
  <div v-if="forbidden" class="card">
    <UAlert
      color="error"
      variant="subtle"
      title="You need administrator permissions to view device sync."
    />
  </div>
  <template v-else>
    <PageFormBar page>
      <template #title>
        <span class="inline-flex items-center gap-1">
          Device sync
          <InfoPopover label="About device sync">
            <ul>
              <li>Reads interfaces, addresses, and connections into NetBox.</li>
              <li>NetBox connection settings are shared with Sources → Netbox.</li>
              <li>Per-device logins are the credentials below.</li>
              <li>The same logins are used for service push, config rebind, and VLAN push.</li>
            </ul>
          </InfoPopover>
        </span>
      </template>
      <UButton
        label="Save"
        icon="i-lucide-check"
        :loading="settingsSaving"
        :disabled="settingsLoading"
        @click="saveDeviceSyncSettings"
      />
    </PageFormBar>
    <div class="card mb-6">
      <div v-if="settingsLoading" class="flex justify-center p-4">
        <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
      </div>

      <div v-else class="flex flex-col gap-6">
        <UFormField label="Enabled">
          <USwitch v-model="settings.device_sync_enabled" />
        </UFormField>
        <UFormField>
          <template #label>
            Parallel workers
            <InfoPopover label="About parallel workers">
              <ul>
                <li>
                  How many devices are handled at once while connecting and in each NetBox phase.
                </li>
                <li>A phase finishes for every device before the next phase starts.</li>
                <li>Blank or invalid is saved as 8.</li>
              </ul>
            </InfoPopover>
          </template>
          <UInputNumber
            v-model="settings.device_sync_workers"
            :min="1"
            :step="1"
            :format-options="{ useGrouping: false }"
            class="w-32"
          />
        </UFormField>
        <UFormField v-for="svc in serviceSources" :key="svc.id">
          <template #label>
            {{ svc.label }}
            <InfoPopover :label="`About ${svc.label}`">
              <ul>
                <li v-for="point in svc.points" :key="point">{{ point }}</li>
              </ul>
            </InfoPopover>
          </template>
          <USwitch
            :model-value="serviceEnabled(svc.id)"
            @update:model-value="setServiceEnabled(svc.id, $event)"
          />
        </UFormField>
        <UFormField label="VRFs allocated in the global table">
          <UTextarea
            v-model="settings.device_sync_vrf_in_global"
            :rows="4"
            placeholder="One VRF name per line"
            class="w-full"
          />
        </UFormField>
        <UFormField>
          <template #label>
            Netbox device states to sync
            <InfoPopover label="About device states">
              <ul>
                <li>One status per line.</li>
                <li>Active matches the NetBox status active.</li>
                <li>Empty syncs every status.</li>
              </ul>
            </InfoPopover>
          </template>
          <UTextarea
            v-model="settings.device_sync_device_states"
            :rows="4"
            placeholder="One state per line, e.g. Active"
            class="w-full"
          />
        </UFormField>
        <UFormField label="Ignore devices">
          <UTextarea
            v-model="settings.device_sync_device_ignore"
            :rows="4"
            placeholder="One device name per line"
            class="w-full"
          />
        </UFormField>
        <UFormField>
          <template #label>
            Netbox VLAN group
            <InfoPopover label="About the VLAN group">
              <ul>
                <li>One global NetBox VLAN group for every synced VLAN.</li>
                <li>Also used for each interface's untagged and tagged VLANs.</li>
                <li>Empty disables VLAN sync.</li>
              </ul>
            </InfoPopover>
          </template>
          <UInput
            v-model="settings.device_sync_vlan_group_name"
            placeholder="e.g. Global VLANs"
            class="w-full"
          />
        </UFormField>
        <UFormField>
          <template #label>
            Prefix namespace
            <InfoPopover label="About the prefix namespace">
              <ul>
                <li>Discovered prefixes are ensured in this IPAM namespace.</li>
                <li>Empty skips that step.</li>
                <li>The Netbox namespace allows the same prefix in more than one VRF.</li>
              </ul>
            </InfoPopover>
          </template>
          <UInput
            v-model="settings.device_sync_prefix_namespace"
            placeholder="e.g. discovery"
            class="w-full"
          />
        </UFormField>
      </div>
    </div>

    <div class="card">
      <div class="flex flex-wrap gap-2 items-center justify-between mb-4">
        <div class="flex items-center gap-2">
          <h4 class="m-0">Credentials</h4>
          <InfoPopover label="About credentials">
            <ul>
              <li>Used for device sync, service push, config rebind, and interface refresh.</li>
              <li>Name is a device name, or <code>default</code> for every other device.</li>
              <li>SNMP community is for LLDP neighbors.</li>
              <li>EOS uses its REST API and ignores the community.</li>
            </ul>
          </InfoPopover>
          <UButton label="New" icon="i-lucide-plus" color="neutral" size="sm" @click="openNew" />
        </div>
        <SearchInput v-model="search" />
      </div>

      <UTable
        v-model:sorting="sorting"
        :data="filtered"
        :columns="columns"
        :loading="loading"
        :empty="
          error ||
          (search && auths.length
            ? 'Nothing matches the search.'
            : 'No device sync credentials found.')
        "
        :virtualize="{ estimateSize: 46 }"
        class="max-h-[calc(100vh-380px)]"
      >
        <template
          v-for="col in columns.filter((c) => c.accessorKey)"
          :key="col.accessorKey"
          #[`${col.accessorKey}-header`]="{ column }"
        >
          <SortableColumnHeader :column="column" :label="col.header" />
        </template>

        <template #actions-cell="{ row }">
          <UButton
            icon="i-lucide-pencil"
            variant="outline"
            size="sm"
            @click="editDeviceSyncAuth(row.original)"
          />
        </template>
      </UTable>
    </div>
  </template>

  <FormModal v-model:open="authDialog" :source="auth" title="Device Sync Credentials">
    <template #body>
      <div class="flex flex-col gap-4">
        <UFormField label="Name">
          <UInput
            v-model.trim="auth.name"
            :color="submitted && !auth.name?.trim() ? 'error' : undefined"
            :highlight="submitted && !auth.name?.trim()"
            placeholder='device name, or "default"'
            autofocus
            class="w-full"
          />
          <small v-if="submitted && !auth.name?.trim()" class="text-red-500"
            >Name is required.</small
          >
        </UFormField>
        <UFormField label="Username">
          <UInput v-model="auth.username" class="w-full" />
        </UFormField>
        <UFormField label="Password">
          <PasswordInput v-model="auth.password" class="w-full" />
          <small v-if="auth.id" class="text-muted-color"
            >Leave blank to keep the current password.</small
          >
        </UFormField>
        <UFormField>
          <template #label>
            SNMP community
            <InfoPopover label="About the SNMP community">
              <ul>
                <li>SNMPv2c community for LLDP neighbors on VRP, IOS-XR, SR OS, and Cisco SMB.</li>
                <li>Empty skips neighbor sync for devices that use this row.</li>
                <li>EOS does not use it.</li>
              </ul>
            </InfoPopover>
          </template>
          <UInput v-model="auth.snmp_community" class="w-full" />
        </UFormField>
      </div>
    </template>

    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="auth.id"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deleting"
          @click="performDelete"
        />
        <UButton class="ms-auto" label="Cancel" icon="i-lucide-x" variant="ghost" @click="close" />
        <UButton label="Save" icon="i-lucide-check" :loading="saving" @click="saveDeviceSyncAuth" />
      </div>
    </template>
  </FormModal>
</template>
