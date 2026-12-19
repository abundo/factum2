<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { createSite, deleteSite, getSites, updateSite } from '@/api/sites'
import { getAttachments } from '@/api/dcim'
import { mediaSrc } from '@/utils/media'
import FormModal from '@/components/FormModal.vue'
import InfoPopover from '@/components/InfoPopover.vue'
import PageFormBar from '@/components/PageFormBar.vue'
import SearchInput from '@/components/SearchInput.vue'
import SiteTree from '@/components/SiteTree.vue'
import { useConfirm } from '@/composables/useConfirm'
import { confirmDiscard, useUnsaved } from '@/composables/useFormGuard'
import { useAuthStore } from '@/stores/auth'

defineOptions({ name: 'SitePage' })

const toast = useToast()
const router = useRouter()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const treeRef = ref(null)
const filter = ref('')
const selected = ref(null)
const sites = ref([])
const form = ref(emptyForm())
const saved = ref('')
const saving = ref(false)
const dialog = ref(null)
// The create dialog reuses `form`. Its own guard covers that case, so the
// page only tracks the selected-site form.
function formSnapshot() {
  return JSON.stringify(form.value)
}
function markSaved() {
  saved.value = formSnapshot()
}
function pageDirty() {
  return dialog.value !== 'create' && saved.value !== '' && formSnapshot() !== saved.value
}
useUnsaved(pageDirty)
const menu = ref({ open: false, x: 0, y: 0, node: null })
const siteImages = ref([])

const canWrite = computed(() => authStore.canWrite)
const isLocal = computed(() => selected.value && selected.value.source !== 'netbox')
const canSave = computed(() => canWrite.value && !!selected.value)
const parentInNetbox = computed(() => {
  const id = form.value.parent_id
  if (!id) return false
  const parent = sites.value.find((s) => s.id === id)
  return !!parent && (parent.source === 'netbox' || !!parent.netbox_id)
})
const netboxLocked = computed(
  () => parentInNetbox.value || selected.value?.source === 'netbox' || !!selected.value?.netbox_id,
)
watch(parentInNetbox, (on) => {
  if (on) form.value.netbox = true
})

const parentItems = computed(() => {
  const skip = new Set()
  if (selected.value?.id && dialog.value !== 'create') skip.add(selected.value.id)
  const items = [{ label: '(root)', value: 0 }]
  for (const s of sites.value) {
    if (skip.has(s.id)) continue
    items.push({ label: s.name, value: s.id })
  }
  return items
})

const menuItems = computed(() => itemsFor(menu.value.node))

function emptyForm() {
  return {
    name: '',
    parent_id: null,
    latitude: '',
    longitude: '',
    netbox: false,
    status: '',
    facility: '',
    time_zone: '',
    description: '',
    physical_address: '',
    shipping_address: '',
    comments: '',
    tenant: '',
    asns: '',
  }
}

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

function applyFilter(q) {
  treeRef.value?.filter(q)
}

function sourceLabel(source) {
  if (source === 'netbox') return 'NetBox'
  if (source === 'factum') return 'Factum'
  return source || ''
}

function sourceBadgeColor(source) {
  if (source === 'factum') return 'success'
  if (source === 'netbox') return 'neutral'
  return 'neutral'
}

function itemsFor(node) {
  const items = []
  if (node) {
    items.push({ id: 'expand', label: 'Expand' }, { id: 'collapse', label: 'Collapse' })
  }
  if (!canWrite.value) return items
  if (items.length) items.push({ id: 'sep' })
  items.push({ id: 'add', label: node ? 'Add child site' : 'Add site' })
  return items
}

async function onSelect(node) {
  // setActive back onto the current site fires this again.
  if (selected.value?.key && node?.key === selected.value.key) return
  if (pageDirty()) {
    if (!(await confirmDiscard())) {
      treeRef.value?.selectKey(selected.value.key)
      return
    }
  }
  selected.value = node
  fillForm(node)
  siteImages.value = []
  if (node?.id) {
    getAttachments('site', node.id)
      .then((rows) => {
        siteImages.value = rows ?? []
      })
      .catch(() => {
        siteImages.value = []
      })
  }
}

function fillForm(node) {
  if (!node) {
    form.value = emptyForm()
    markSaved()
    return
  }
  const row = sites.value.find((s) => s.id === node.id) || node
  form.value = {
    name: row.name || node.title || node.name || '',
    parent_id: row.parent_id || node.parent_id || 0,
    latitude: row.latitude || node.latitude || '',
    longitude: row.longitude || node.longitude || '',
    netbox: row.source === 'netbox' || node.source === 'netbox' || !!row.netbox_id || !!node.netbox_id,
    status: row.status || '',
    facility: row.facility || '',
    time_zone: row.time_zone || '',
    description: row.description || '',
    physical_address: row.physical_address || '',
    shipping_address: row.shipping_address || '',
    comments: row.comments || '',
    tenant: row.tenant || '',
    asns: row.asns || '',
  }
  markSaved()
}

function loadSites() {
  return getSites()
    .then((data) => {
      sites.value = data ?? []
      if (selected.value && !pageDirty()) fillForm(selected.value)
    })
    .catch(() => {
      sites.value = []
    })
}

function onContextMenu({ x, y, node }) {
  menu.value = { open: true, x, y, node }
}

function closeMenu() {
  menu.value = { ...menu.value, open: false }
}

function runMenu(id) {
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
  if (id === 'add') {
    openCreate(node?.id ?? 0)
  }
}

async function openCreate(parentId = 0) {
  if (pageDirty() && !(await confirmDiscard())) return
  form.value = {
    name: '',
    parent_id: parentId || 0,
    latitude: '',
    longitude: '',
    netbox: authStore.netboxEnabled,
  }
  dialog.value = 'create'
}

function parseCoord(v) {
  if (v === '' || v == null) return 0
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function payloadFromForm() {
  const parent = form.value.parent_id
  return {
    name: (form.value.name ?? '').trim(),
    parent_id: !parent || parent === 0 ? null : Number(parent),
    latitude: parseCoord(form.value.latitude),
    longitude: parseCoord(form.value.longitude),
    netbox: !!form.value.netbox || parentInNetbox.value,
    status: (form.value.status || '').trim(),
    facility: (form.value.facility || '').trim(),
    time_zone: (form.value.time_zone || '').trim(),
    description: (form.value.description || '').trim(),
    physical_address: (form.value.physical_address || '').trim(),
    shipping_address: (form.value.shipping_address || '').trim(),
    comments: (form.value.comments || '').trim(),
    tenant: (form.value.tenant || '').trim(),
    asns: (form.value.asns || '').trim(),
  }
}

function saveCreate() {
  const payload = payloadFromForm()
  if (!payload.name) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  saving.value = true
  const revealKeys = payload.parent_id ? treeRef.value?.keyPath(String(payload.parent_id)) : []
  createSite(payload)
    .then(() => {
      dialog.value = null
      return Promise.all([treeRef.value?.reload(revealKeys), loadSites()])
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Create failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

function saveSelected() {
  if (!canSave.value || !selected.value?.id) return
  const payload = payloadFromForm()
  if (!payload.name) {
    toast.add({ color: 'error', title: 'Name is required' })
    return
  }
  saving.value = true
  const revealKeys = selected.value.key ? treeRef.value?.keyPath(selected.value.key) : []
  updateSite(selected.value.id, payload)
    .then(() => {
      markSaved()
      return Promise.all([treeRef.value?.reload(revealKeys), loadSites()])
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Save failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

async function performDelete() {
  if (!canSave.value || !selected.value?.id) return
  const name = (form.value.name || selected.value.title || 'site').trim()
  if (!(await confirmDelete(`site ${name}`))) return
  saving.value = true
  deleteSite(selected.value.id)
    .then(() => {
      selected.value = null
      fillForm(null)
      return Promise.all([treeRef.value?.reload(), loadSites()])
    })
    .catch((err) =>
      toast.add({ color: 'error', title: 'Error', description: errMsg(err, 'Delete failed.') }),
    )
    .finally(() => {
      saving.value = false
    })
}

function onDocClick() {
  if (menu.value.open) closeMenu()
}

onMounted(() => {
  document.addEventListener('click', onDocClick)
  loadSites()
})
onBeforeUnmount(() => document.removeEventListener('click', onDocClick))
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-3 shrink-0">
      <div class="flex items-center gap-1">
        <h4 class="m-0">Sites</h4>
        <InfoPopover label="About sites">
          <ul>
            <li>NetBox regions, sites, and locations appear as one site tree.</li>
            <li>Add a Factum site under any node. Right-click to add a child.</li>
            <li>NetBox-synced rows are read-only.</li>
          </ul>
        </InfoPopover>
      </div>
      <div class="flex flex-wrap gap-2 items-center">
        <SearchInput
          v-model="filter"
          placeholder="Filter..."
          class="w-56"
          @update:model-value="applyFilter"
        />
        <UButton
          icon="i-lucide-unfold-vertical"
          variant="outline"
          color="neutral"
          size="sm"
          title="Expand all"
          @click="treeRef?.expandAll()"
        />
        <UButton
          icon="i-lucide-fold-vertical"
          variant="outline"
          color="neutral"
          size="sm"
          title="Collapse all"
          @click="treeRef?.collapseAll()"
        />
        <UButton
          v-if="canWrite"
          icon="i-lucide-plus"
          size="sm"
          label="Site"
          @click="openCreate(0)"
        />
      </div>
    </div>
    <div class="flex min-h-0 flex-1 flex-row overflow-hidden">
      <div class="flex shrink-0 flex-col overflow-hidden" style="width: 520px; min-width: 320px">
        <SiteTree ref="treeRef" class="h-full" @contextmenu="onContextMenu" @select="onSelect" />
      </div>
      <div class="flex min-w-64 min-h-0 flex-1 flex-col overflow-auto pl-6">
        <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-auto max-w-lg">
          <div v-if="!selected" class="text-muted-color text-sm">Select a site to see details.</div>
          <template v-else>
            <PageFormBar>
              <template #title>
                <div>
                  <div class="truncate">{{ form.name || selected.title }}</div>
                  <div class="mt-1">
                    <UBadge
                      :label="sourceLabel(selected.source)"
                      :color="sourceBadgeColor(selected.source)"
                      variant="subtle"
                    />
                  </div>
                </div>
              </template>
              <UButton v-if="canSave" label="Save" :loading="saving" @click="saveSelected" />
            </PageFormBar>
            <div v-if="authStore.netboxEnabled || form.netbox || netboxLocked">
              <UCheckbox
                v-model="form.netbox"
                :disabled="!canSave || netboxLocked"
                label="Also create in NetBox"
              />
              <p v-if="parentInNetbox" class="mt-1 text-sm text-muted-color">
                A child of a NetBox site is always created in NetBox.
              </p>
            </div>
            <UFormField label="Name">
              <UInput v-model="form.name" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Parent">
              <USelect
                v-model="form.parent_id"
                :items="parentItems"
                :disabled="!canSave"
                class="w-full"
              />
            </UFormField>
            <UFormField label="Latitude">
              <UInput v-model="form.latitude" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Longitude">
              <UInput v-model="form.longitude" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Status">
              <UInput v-model="form.status" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Facility">
              <UInput v-model="form.facility" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Time zone">
              <UInput v-model="form.time_zone" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Description">
              <UInput v-model="form.description" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Physical address">
              <UTextarea v-model="form.physical_address" :disabled="!canSave" class="w-full" :rows="2" />
            </UFormField>
            <UFormField label="Shipping address">
              <UTextarea v-model="form.shipping_address" :disabled="!canSave" class="w-full" :rows="2" />
            </UFormField>
            <UFormField label="Tenant">
              <UInput v-model="form.tenant" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="ASNs">
              <UInput v-model="form.asns" :disabled="!canSave" class="w-full" />
            </UFormField>
            <UFormField label="Comments">
              <UTextarea v-model="form.comments" :disabled="!canSave" class="w-full" :rows="2" />
            </UFormField>
            <div v-if="siteImages.length" class="flex flex-wrap gap-3">
              <img
                v-for="img in siteImages"
                :key="img.id"
                :src="mediaSrc(img.image_url)"
                :alt="img.name || 'Site image'"
                class="max-h-40 rounded border border-default"
              />
            </div>
            <div class="flex flex-wrap gap-2">
              <UButton
                label="Floor plans"
                size="sm"
                variant="outline"
                color="neutral"
                @click="router.push({ path: '/dcim/floor-plans', query: { site_id: selected.id } })"
              />
              <UButton
                label="Racks"
                size="sm"
                variant="outline"
                color="neutral"
                @click="router.push('/dcim/racks')"
              />
              <UButton
                label="Connections"
                size="sm"
                variant="outline"
                color="neutral"
                @click="router.push({ path: '/dcim/connections', query: { site_id: selected.id } })"
              />
            </div>
            <div v-if="canSave">
              <UButton
                label="Delete"
                icon="i-lucide-trash"
                color="error"
                variant="ghost"
                :loading="saving"
                @click="performDelete"
              />
            </div>
          </template>
        </div>
      </div>
    </div>
  </div>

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
    :open="dialog === 'create'"
    :source="form"
    title="New site"
    @update:open="
      (v) => {
        if (!v) {
          dialog = null
          fillForm(selected)
        }
      }
    "
  >
    <template #body>
      <div class="flex flex-col gap-4">
        <div v-if="authStore.netboxEnabled || form.netbox || netboxLocked">
          <UCheckbox v-model="form.netbox" :disabled="netboxLocked" label="Also create in NetBox" />
          <p v-if="parentInNetbox" class="mt-1 text-sm text-muted-color">
            A child of a NetBox site is always created in NetBox.
          </p>
        </div>
        <UFormField label="Name">
          <UInput v-model="form.name" class="w-full" autofocus />
        </UFormField>
        <UFormField label="Parent">
          <USelect v-model="form.parent_id" :items="parentItems" class="w-full" />
        </UFormField>
        <UFormField label="Latitude">
          <UInput v-model="form.latitude" class="w-full" />
        </UFormField>
        <UFormField label="Longitude">
          <UInput v-model="form.longitude" class="w-full" />
        </UFormField>
        <UFormField label="Status">
          <UInput v-model="form.status" class="w-full" />
        </UFormField>
        <UFormField label="Facility">
          <UInput v-model="form.facility" class="w-full" />
        </UFormField>
        <UFormField label="Description">
          <UInput v-model="form.description" class="w-full" />
        </UFormField>
        <UFormField label="Physical address">
          <UTextarea v-model="form.physical_address" class="w-full" :rows="2" />
        </UFormField>
      </div>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" label="Cancel" variant="ghost" @click="close" />
        <UButton label="Add" :loading="saving" @click="saveCreate" />
      </div>
    </template>
  </FormModal>
</template>
