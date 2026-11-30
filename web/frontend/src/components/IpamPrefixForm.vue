<script setup>
import { computed, ref, useId, watch } from 'vue'
import { getCustomers } from '@/api/customers'
import { useAuthStore } from '@/stores/auth'

defineOptions({ name: 'IpamPrefixForm' })

const form = defineModel({ type: Object, required: true })
const props = defineProps({
  prefixDisabled: { type: Boolean, default: false },
  disabled: { type: Boolean, default: false },
  autofocusPrefix: { type: Boolean, default: false },
  autofocusDescription: { type: Boolean, default: false },
  showVrf: { type: Boolean, default: false },
  vrfName: { type: String, default: '' },
  showSynced: { type: Boolean, default: false },
})

const statusChoices = [
  { label: 'Container', value: 'container' },
  { label: 'Active', value: 'active' },
  { label: 'Reserved', value: 'reserved' },
  { label: 'Deprecated', value: 'deprecated' },
]

const statusItems = computed(() => {
  const items = statusChoices.slice()
  const cur = (form.value.status || '').trim()
  if (cur && !items.some((item) => item.value === cur)) {
    items.push({ label: cur, value: cur })
  }
  return items
})

const customers = ref([])
const customerItems = computed(() => {
  const items = [{ id: 0, name: '—' }]
  for (const row of customers.value) {
    items.push({ id: row.id, name: row.name })
  }
  const id = Number(form.value.customer_id) || 0
  if (id && !items.some((item) => item.id === id)) {
    items.push({ id, name: form.value.customer_name || `Customer ${id}` })
  }
  return items
})

watch(
  () => props.showSynced,
  (on) => {
    if (!on || customers.value.length) return
    getCustomers()
      .then((rows) => {
        customers.value = rows ?? []
      })
      .catch(() => {})
  },
  { immediate: true },
)

const authStore = useAuthStore()
const uid = useId()

function defaultGatewayHint(prefix) {
  const s = (prefix || '').trim()
  const slash = s.lastIndexOf('/')
  if (slash < 0) return ''
  const addr = s.slice(0, slash)
  const bits = Number(s.slice(slash + 1))
  if (!Number.isInteger(bits)) return ''
  if (addr.includes('.')) {
    const parts = addr.split('.').map((p) => Number(p))
    if (parts.length !== 4 || parts.some((n) => !Number.isInteger(n) || n < 0 || n > 255)) {
      return ''
    }
    if (bits > 30) return addr
    const mask = bits === 0 ? 0 : (~0 << (32 - bits)) >>> 0
    let n = ((parts[0] << 24) | (parts[1] << 16) | (parts[2] << 8) | parts[3]) >>> 0
    n = (n & mask) + 1
    return [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join('.')
  }
  if (bits <= 126 && addr.includes(':')) {
    if (addr.endsWith('::')) return `${addr}1`
    if (addr.endsWith('::0')) return addr.slice(0, -1) + '1'
  }
  return ''
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div>
      <label class="block font-bold mb-2">Prefix</label>
      <UInput
        v-model="form.prefix"
        placeholder="10.0.1.0/24"
        class="w-full"
        :disabled="disabled || prefixDisabled"
        :autofocus="autofocusPrefix"
      />
    </div>
    <div v-if="showVrf">
      <label class="block font-bold mb-2">VRF</label>
      <UInput :model-value="vrfName || '—'" disabled class="w-full" />
    </div>
    <div>
      <label class="block font-bold mb-2">Description</label>
      <UInput
        v-model="form.description"
        class="w-full"
        :disabled="disabled"
        :autofocus="autofocusDescription"
      />
    </div>
    <template v-if="showSynced">
      <div>
        <label class="block font-bold mb-2">Status</label>
        <USelectMenu
          v-model="form.status"
          :items="statusItems"
          value-key="value"
          label-key="label"
          placeholder="Active"
          class="w-full"
          :disabled="disabled"
        />
      </div>
      <div>
        <label class="block font-bold mb-2">Role</label>
        <UInput v-model="form.role" class="w-full" :disabled="disabled" />
      </div>
      <div class="flex items-center gap-2">
        <USwitch v-model="form.is_pool" :id="uid + '-pool'" :disabled="disabled" />
        <label :for="uid + '-pool'" class="font-bold">Is a pool</label>
      </div>
      <div>
        <label class="block font-bold mb-2">Customer</label>
        <USelectMenu
          v-model="form.customer_id"
          :items="customerItems"
          value-key="id"
          label-key="name"
          class="w-full"
          :disabled="disabled"
        />
      </div>
      <div>
        <label class="block font-bold mb-2">Comment</label>
        <UTextarea v-model="form.comment" :rows="3" class="w-full" :disabled="disabled" />
      </div>
    </template>
    <template v-if="authStore.dhcpEnabled">
      <div class="flex items-center gap-2">
        <USwitch v-model="form.dhcp_enabled" :id="uid + '-dhcp'" :disabled="disabled" />
        <label :for="uid + '-dhcp'" class="font-bold">DHCP server</label>
      </div>
      <template v-if="form.dhcp_enabled">
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="block font-bold mb-2">Range start</label>
            <UInput
              v-model="form.dhcp_range_start"
              placeholder="192.0.2.100"
              class="w-full"
              :disabled="disabled"
            />
          </div>
          <div>
            <label class="block font-bold mb-2">Range end</label>
            <UInput
              v-model="form.dhcp_range_end"
              placeholder="192.0.2.200"
              class="w-full"
              :disabled="disabled"
            />
          </div>
        </div>
        <small class="text-muted-color -mt-2"
          >Must sit inside the prefix. Leave empty for reservations only.</small
        >
        <div>
          <label class="block font-bold mb-2">Default gateway</label>
          <UInput
            v-model="form.dhcp_gateway"
            :placeholder="defaultGatewayHint(form.prefix) || 'first address in prefix'"
            class="w-full"
            :disabled="disabled"
          />
          <small class="block text-muted-color mt-1"
            >Empty uses the first usable address in the prefix.</small
          >
        </div>
        <div>
          <label class="block font-bold mb-2">DNS servers</label>
          <UTextarea
            v-model="form.dhcp_dns_servers"
            :rows="2"
            placeholder="Leave empty to use the default"
            class="w-full"
            :disabled="disabled"
          />
          <small class="text-muted-color"
            >One IP per line. Empty uses Destinations → DHCP → Default DNS servers.</small
          >
        </div>
      </template>
    </template>
  </div>
</template>
