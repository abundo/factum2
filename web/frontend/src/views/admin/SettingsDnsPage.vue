<script setup>
import DestinationFilterFields from '@/components/DestinationFilterFields.vue'
import SettingsFormPage from '@/components/SettingsFormPage.vue'
</script>

<template>
  <SettingsFormPage title="DNS">
    <template #info>
      <InfoPopover label="About DNS sync">
        <ul>
          <li>This page is device-record sync, not the zone editor.</li>
          <li>File fields are <code>worker.paths</code> names, not filesystem paths.</li>
          <li>Set the path in each worker's <code>factum2-worker.yaml</code>.</li>
        </ul>
      </InfoPopover>
    </template>
    <template #default="{ settings }">
      <div class="flex items-center gap-2">
        <USwitch v-model="settings.dns_enabled" id="dns_enabled" />
        <label for="dns_enabled" class="font-bold">Enabled</label>
      </div>
      <div>
        <LabelInfo label="Destination file" for-id="dns_dest_file">
          <ul>
            <li>JSON records file. Blank uses <code>dns_dest_file</code>.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="dns_dest_file"
          v-model="settings.dns_dest_file"
          placeholder="dns_dest_file"
          class="w-full"
        />
      </div>
      <DestinationFilterFields :settings="settings" prefix="dns" />
      <div>
        <LabelInfo label="Include file" for-id="dns_zones_file">
          <ul>
            <li>Usually <code>dns_zones_file</code>.</li>
            <li>
              With the zone editor on, factum2-dns writes SOA, templates, policies, and zones.
            </li>
            <li>
              Include that path from <code>/etc/dnsmgr2/dnsmgr2.yaml</code>, after
              <code>host_dns_template</code>.
            </li>
            <li>Blank skips the write when the zone editor is off.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="dns_zones_file"
          v-model="settings.dns_zones_file"
          placeholder="dns_zones_file"
          class="w-full"
        />
      </div>
    </template>
  </SettingsFormPage>
</template>
