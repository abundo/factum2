<script setup>
import SettingsFormPage from '@/components/SettingsFormPage.vue'
</script>

<template>
  <SettingsFormPage title="DHCP">
    <template #info>
      <InfoPopover label="About DHCP">
        <ul>
          <li>Off by default.</li>
          <li>Per-prefix range, gateway, and DNS servers in IPAM.</li>
          <li>MAC column on DNS records for reservations.</li>
          <li>Turning it off hides those fields. Stored data stays.</li>
          <li>Kea paths and <code>host_dhcp_template</code> stay in <code>dnsmgr2.yaml</code>.</li>
        </ul>
      </InfoPopover>
    </template>
    <template #default="{ settings }">
      <div class="flex items-center gap-2">
        <USwitch
          :model-value="!!settings.dhcp_enabled"
          id="dhcp_enabled"
          @update:model-value="settings.dhcp_enabled = $event"
        />
        <label for="dhcp_enabled" class="font-bold">Enabled</label>
      </div>
      <div v-if="settings.dhcp_enabled">
        <LabelInfo label="Default DNS servers" for-id="dhcp_dns_servers">
          <ul>
            <li>Offered unless a prefix sets its own servers.</li>
            <li>The domain name is Settings → Factum → Default domain.</li>
          </ul>
        </LabelInfo>
        <UTextarea
          id="dhcp_dns_servers"
          v-model="settings.dhcp_dns_servers"
          :rows="3"
          placeholder="One IP address per line"
          class="w-full"
        />
      </div>
      <div>
        <LabelInfo label="Include file" for-id="dhcp_prefixes_file">
          <ul>
            <li>A <code>worker.paths</code> name, usually <code>dns_prefixes_file</code>.</li>
            <li>The path itself is only in the worker YAML.</li>
            <li>With DHCP on, factum2-dns writes the prefix list there.</li>
            <li>
              Include that path from <code>/etc/dnsmgr2/dnsmgr2.yaml</code>, after
              <code>host_dhcp_template</code>.
            </li>
            <li>Blank skips the write when DHCP is off.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="dhcp_prefixes_file"
          v-model="settings.dhcp_prefixes_file"
          placeholder="dns_prefixes_file"
          class="w-full"
        />
      </div>
    </template>
  </SettingsFormPage>
</template>
