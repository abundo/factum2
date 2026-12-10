<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import PasswordInput from '@/components/PasswordInput.vue'
import SearchInput from '@/components/SearchInput.vue'
import { useSearch, valuesText } from '@/utils/search'
import {
  createCertChallenge,
  deleteCertChallenge,
  listCertChallenges,
  updateCertChallenge,
} from '@/api/certs'

defineOptions({ name: 'CertChallengesPage' })

const props = defineProps({
  active: { type: Boolean, default: true },
  refresh: { type: Number, default: 0 },
})

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const items = ref([])
const dialog = ref(false)
const saving = ref(false)
const deleting = ref(false)
const editing = ref(null)
const form = reactive(emptyForm())

const columns = [
  { id: 'actions', header: '' },
  { accessorKey: 'name', header: 'Name' },
  { accessorKey: 'kind', header: 'Kind' },
  { accessorKey: 'provider', header: 'Provider' },
  { accessorKey: 'rfc2136_nameserver', header: 'Nameserver' },
]
const { search, filtered } = useSearch(items, (row) =>
  valuesText(row.name, row.kind, row.provider, row.rfc2136_nameserver),
)

function emptyForm() {
  return {
    name: '',
    kind: 'dns-01',
    provider: 'rfc2136',
    dns_timeout: 10,
    resolvers: '',
    disable_authoritative_nameservers: false,
    disable_recursive_nameservers: false,
    propagation_wait: '',
    rfc2136_nameserver: '',
    rfc2136_tsig_algorithm: 'hmac-sha256.',
    rfc2136_tsig_key: '',
    rfc2136_tsig_secret: '',
    rfc2136_tsig_file: '',
    rfc2136_ttl: 120,
    rfc2136_propagation_timeout: '',
    rfc2136_polling_interval: '',
    extra_env: '',
  }
}

function errMsg(err, fallback) {
  return err.response?.data?.error ?? fallback
}

async function load() {
  try {
    items.value = (await listCertChallenges()) ?? []
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to load challenges'), color: 'error' })
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, emptyForm())
  dialog.value = true
}

function openEdit(row) {
  editing.value = row
  Object.assign(form, emptyForm(), row)
  dialog.value = true
}

async function save() {
  saving.value = true
  try {
    const payload = { ...form }
    if (editing.value) {
      await updateCertChallenge(editing.value.id, payload)
    } else {
      await createCertChallenge(payload)
    }
    dialog.value = false
    await load()
    toast.add({ title: 'Saved', color: 'success' })
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to save challenge'), color: 'error' })
  } finally {
    saving.value = false
  }
}

async function remove() {
  if (!editing.value) return
  if (!(await confirmDelete(`challenge ${editing.value.name}`))) return
  deleting.value = true
  try {
    await deleteCertChallenge(editing.value.id)
    dialog.value = false
    await load()
  } catch (err) {
    toast.add({ title: errMsg(err, 'Failed to delete challenge'), color: 'error' })
  } finally {
    deleting.value = false
  }
}

onMounted(() => {
  if (props.active) load()
})
watch(
  () => [props.active, props.refresh],
  ([active]) => {
    if (active) load()
  },
)
</script>

<template>
  <div class="card">
    <div class="flex items-center justify-between mb-4">
      <div>
        <div class="flex items-center gap-1">
          <div class="font-semibold text-lg">DNS-01 challenges</div>
          <InfoPopover label="About DNS-01 challenges">
            <ul>
              <li>RFC2136 dynamic updates for DNS-01.</li>
              <li>Credentials are written to the lego .env on sync.</li>
            </ul>
          </InfoPopover>
        </div>
      </div>
      <UButton
        v-if="authStore.canWrite"
        icon="i-lucide-plus"
        label="New challenge"
        @click="openCreate"
      />
    </div>
    <SearchInput v-model="search" class="mb-3 max-w-xs" />
    <UTable
      :data="filtered"
      :columns="columns"
      :empty="search && items.length ? 'Nothing matches the search.' : 'No challenges found.'"
    >
      <template #actions-cell="{ row }">
        <UButton
          v-if="authStore.canWrite"
          size="sm"
          variant="outline"
          icon="i-lucide-pencil"
          @click="openEdit(row.original)"
        />
      </template>
    </UTable>
  </div>

  <FormModal
    v-model:open="dialog"
    :source="form"
    :title="editing ? 'Edit challenge' : 'New challenge'"
  >
    <template #body>
      <form id="cert-challenge-form" class="space-y-3" @submit.prevent="save">
        <UFormField label="Name">
          <UInput v-model="form.name" class="w-full" required />
        </UFormField>
        <UFormField label="Kind">
          <UInput v-model="form.kind" class="w-full" disabled />
        </UFormField>
        <UFormField label="Provider">
          <UInput v-model="form.provider" class="w-full" disabled />
        </UFormField>
        <UFormField label="RFC2136 nameserver">
          <UInput
            v-model="form.rfc2136_nameserver"
            class="w-full font-mono"
            placeholder="ns.example.com:53"
          />
        </UFormField>
        <UFormField label="TSIG algorithm">
          <UInput v-model="form.rfc2136_tsig_algorithm" class="w-full font-mono" />
        </UFormField>
        <UFormField label="TSIG key">
          <UInput v-model="form.rfc2136_tsig_key" class="w-full" />
        </UFormField>
        <UFormField label="TSIG secret">
          <PasswordInput v-model="form.rfc2136_tsig_secret" />
        </UFormField>
        <UFormField label="TSIG key file (optional)">
          <UInput v-model="form.rfc2136_tsig_file" class="w-full" />
        </UFormField>
        <UFormField label="TXT TTL">
          <UInput v-model.number="form.rfc2136_ttl" type="number" class="w-full" />
        </UFormField>
        <UFormField label="Resolvers (one host:port per line)">
          <UTextarea v-model="form.resolvers" :rows="2" class="w-full font-mono" />
        </UFormField>
        <UFormField label="DNS timeout (seconds)">
          <UInput v-model.number="form.dns_timeout" type="number" class="w-full" />
        </UFormField>
        <div class="flex items-center gap-2">
          <USwitch v-model="form.disable_authoritative_nameservers" id="noauth" />
          <label for="noauth">Skip authoritative NS propagation check</label>
        </div>
        <div class="flex items-center gap-2">
          <USwitch v-model="form.disable_recursive_nameservers" id="norec" />
          <label for="norec">Skip recursive resolver propagation check</label>
        </div>
        <UFormField label="Extra env (KEY=value per line)">
          <UTextarea v-model="form.extra_env" :rows="3" class="w-full font-mono" />
        </UFormField>
      </form>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="editing && authStore.canWrite"
          color="error"
          variant="ghost"
          icon="i-lucide-trash"
          label="Delete"
          type="button"
          :loading="deleting"
          @click="remove"
        />
        <UButton class="ms-auto" color="neutral" variant="ghost" type="button" @click="close"
          >Cancel</UButton
        >
        <UButton type="submit" form="cert-challenge-form" :loading="saving">Save</UButton>
      </div>
    </template>
  </FormModal>
</template>
