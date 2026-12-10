<script setup>
import DestinationFilterFields from '@/components/DestinationFilterFields.vue'
import PasswordInput from '@/components/PasswordInput.vue'
import SettingsFormPage from '@/components/SettingsFormPage.vue'
</script>

<template>
  <SettingsFormPage title="Oxidized">
    <template #default="{ settings }">
      <div class="flex items-center gap-2">
        <USwitch v-model="settings.oxidized_enabled" id="oxidized_enabled" />
        <label for="oxidized_enabled" class="font-bold">Enabled</label>
      </div>
      <div>
        <LabelInfo label="API URL" for-id="oxidized_api_url">
          <ul>
            <li>oxidized-web REST API.</li>
            <li>Used by factum2-oxidized and the Oxidized browser.</li>
            <li>The browser runs on this host, so the URL must be reachable from here.</li>
            <li><code>127.0.0.1</code> on the Oxidized server is not enough.</li>
          </ul>
        </LabelInfo>
        <UInput id="oxidized_api_url" v-model="settings.oxidized_api_url" class="w-full" />
      </div>
      <div>
        <label for="oxidized_api_user" class="block font-bold mb-3">API User</label>
        <UInput id="oxidized_api_user" v-model="settings.oxidized_api_user" class="w-full" />
      </div>
      <div>
        <label for="oxidized_api_pass" class="block font-bold mb-3">API Password</label>
        <PasswordInput id="oxidized_api_pass" v-model="settings.oxidized_api_pass" />
      </div>
      <div>
        <LabelInfo label="Destination file" for-id="oxidized_dest_file">
          <ul>
            <li>
              <code>worker.paths</code> name for <code>router.db</code>. Blank uses
              <code>oxidized_dest_file</code>.
            </li>
            <li>The path is only in the worker YAML.</li>
            <li>Each line is <code>name:ip:model</code> (FQDN, primary IPv4, platform).</li>
            <li>Oxidized's CSV source must map name 0, ip 1, model 2.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="oxidized_dest_file"
          v-model="settings.oxidized_dest_file"
          placeholder="oxidized_dest_file"
          class="w-full"
        />
      </div>
      <DestinationFilterFields :settings="settings" prefix="oxidized" />
    </template>
  </SettingsFormPage>
</template>
