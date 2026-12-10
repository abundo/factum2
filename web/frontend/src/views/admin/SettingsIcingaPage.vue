<script setup>
import DestinationFilterFields from '@/components/DestinationFilterFields.vue'
import GoTemplateField from '@/components/GoTemplateField.vue'
import PasswordInput from '@/components/PasswordInput.vue'
import SettingsFormPage from '@/components/SettingsFormPage.vue'
import {
  icingaCertTemplateExample,
  icingaCertTemplateSchema,
  icingaDefaultNotificationSchema,
  icingaDependencyTemplateSchema,
  icingaHostTemplateSchema,
  icingaUserTemplateSchema,
} from '@/utils/goTemplateSchemas'
</script>

<template>
  <SettingsFormPage title="Icinga">
    <template #default="{ settings }">
      <div class="flex items-center gap-2">
        <USwitch v-model="settings.icinga_enabled" id="icinga_enabled" />
        <label for="icinga_enabled" class="font-bold">Enabled</label>
      </div>
      <div>
        <label for="icinga_api_url" class="block font-bold mb-3">API URL</label>
        <UInput id="icinga_api_url" v-model="settings.icinga_api_url" class="w-full" />
      </div>
      <div>
        <label for="icinga_api_user" class="block font-bold mb-3">API User</label>
        <UInput id="icinga_api_user" v-model="settings.icinga_api_user" class="w-full" />
      </div>
      <div>
        <label for="icinga_api_pass" class="block font-bold mb-3">API Password</label>
        <PasswordInput id="icinga_api_pass" v-model="settings.icinga_api_pass" />
      </div>
      <DestinationFilterFields :settings="settings" prefix="icinga" />
      <div class="flex items-center gap-2">
        <USwitch v-model="settings.icinga_monitor_interfaces" id="icinga_monitor_interfaces" />
        <LabelInfo label="Monitor interfaces" for-id="icinga_monitor_interfaces" inline>
          <ul>
            <li>Sync writes one passive service per interface when Interface alarms are set.</li>
            <li><code>factum2-icinga poll --interval 1m</code> reads oper status and counters.</li>
            <li>One SNMPv2c session per device.</li>
            <li>
              Set <code>icinga_command_pipe</code> in the worker YAML so poll can submit in bulk.
            </li>
          </ul>
        </LabelInfo>
      </div>
      <div>
        <LabelInfo label="EOS eAPI user" for-id="icinga_eapi_user">
          <ul>
            <li>Read-only Arista eAPI account.</li>
            <li>Poll uses it for EOS patch-panel status.</li>
            <li>Leave blank and those checks stay UNKNOWN.</li>
          </ul>
        </LabelInfo>
        <UInput id="icinga_eapi_user" v-model="settings.icinga_eapi_user" class="w-full" />
      </div>
      <div>
        <label for="icinga_eapi_password" class="block font-bold mb-3">EOS eAPI password</label>
        <PasswordInput id="icinga_eapi_password" v-model="settings.icinga_eapi_password" />
      </div>
      <div>
        <label for="icinga_snmp_communities" class="block font-bold mb-3">SNMP communities</label>
        <UTextarea
          id="icinga_snmp_communities"
          v-model="settings.icinga_snmp_communities"
          :rows="3"
          placeholder="One SNMPv2c community per line, tried in order"
          class="w-full"
        />
      </div>
      <div>
        <LabelInfo label="Interfaces file" for-id="icinga_interfaces_file">
          <ul>
            <li><code>worker.paths</code> name. Blank uses <code>icinga_interfaces_file</code>.</li>
            <li>The path is only in the worker YAML.</li>
            <li>Include the file next to the hosts file.</li>
            <li>
              Run <code>factum2-icinga poll</code> on the Icinga host. Sync only writes the objects.
            </li>
          </ul>
        </LabelInfo>
        <UInput
          id="icinga_interfaces_file"
          v-model="settings.icinga_interfaces_file"
          placeholder="icinga_interfaces_file"
          class="w-full"
        />
      </div>
      <GoTemplateField
        id="icinga_default_notification"
        v-model="settings.icinga_default_notification"
        label="Default notification"
        :rows="4"
        placeholder="Jet template; inserted into the host object when a device has no alarm destination"
        :schema="icingaDefaultNotificationSchema"
      />
      <div>
        <LabelInfo label="Hosts file" for-id="icinga_hosts_file">
          <ul>
            <li><code>worker.paths</code> name. Blank uses <code>icinga_hosts_file</code>.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="icinga_hosts_file"
          v-model="settings.icinga_hosts_file"
          placeholder="icinga_hosts_file"
          class="w-full"
        />
      </div>
      <GoTemplateField
        id="icinga_host_template"
        v-model="settings.icinga_host_template"
        label="Host template"
        :rows="6"
        placeholder="Jet template, executed with .Device and .Options"
        :schema="icingaHostTemplateSchema"
      />
      <GoTemplateField
        id="icinga_dependency_template"
        v-model="settings.icinga_dependency_template"
        label="Dependency template"
        :rows="6"
        :schema="icingaDependencyTemplateSchema"
      />
      <div>
        <LabelInfo label="Users file" for-id="icinga_users_file">
          <ul>
            <li><code>worker.paths</code> name. Blank uses <code>icinga_users_file</code>.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="icinga_users_file"
          v-model="settings.icinga_users_file"
          placeholder="icinga_users_file"
          class="w-full"
        />
      </div>
      <GoTemplateField
        id="icinga_user_template"
        v-model="settings.icinga_user_template"
        label="User template"
        :rows="6"
        placeholder="Jet template, executed with .Username, .DisplayName and .Email"
        :schema="icingaUserTemplateSchema"
      />
      <div>
        <LabelInfo label="Certificates file" for-id="icinga_certs_file">
          <ul>
            <li>Usually <code>icinga_certs_file</code>.</li>
            <li>factum2-icinga writes the HTTPS certificate checks at that path.</li>
            <li>Include it next to the hosts and users files.</li>
            <li>Blank skips the write when the key is not set on the worker.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="icinga_certs_file"
          v-model="settings.icinga_certs_file"
          placeholder="icinga_certs_file"
          class="w-full"
        />
      </div>
      <GoTemplateField
        id="icinga_cert_template"
        v-model="settings.icinga_cert_template"
        label="Certificate template"
        :rows="12"
        :placeholder="icingaCertTemplateExample"
        :schema="icingaCertTemplateSchema"
      />
    </template>
  </SettingsFormPage>
</template>
