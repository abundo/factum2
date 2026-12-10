<script setup>
import DestinationFilterFields from '@/components/DestinationFilterFields.vue'
import SettingsFormPage from '@/components/SettingsFormPage.vue'
</script>

<template>
  <SettingsFormPage title="Prometheus">
    <template #info>
      <InfoPopover label="About Prometheus">
        <ul>
          <li>Writes a file_sd JSON of SNMP targets for snmp_exporter.</li>
          <li>Includes devices with NetBox <code>monitor_grafana</code> and a primary IPv4.</li>
          <li>The scrape job itself is not generated. Only the target list is.</li>
          <li>File fields are <code>worker.paths</code> names, set in the worker YAML.</li>
        </ul>
      </InfoPopover>
    </template>
    <template #default="{ settings }">
      <div class="flex items-center gap-2">
        <USwitch v-model="settings.prometheus_enabled" id="prometheus_enabled" />
        <label for="prometheus_enabled" class="font-bold">Enabled</label>
      </div>
      <div>
        <LabelInfo label="Destination file" for-id="prometheus_dest_file">
          <ul>
            <li>Blank uses <code>prometheus_dest_file</code>.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="prometheus_dest_file"
          v-model="settings.prometheus_dest_file"
          placeholder="prometheus_dest_file"
          class="w-full"
        />
      </div>
      <div>
        <LabelInfo label="Reload URL" for-id="prometheus_reload_url">
          <ul>
            <li>Optional. POSTed when the target file changes.</li>
            <li>Needs Prometheus <code>--web.enable-lifecycle</code>.</li>
            <li>Leave empty to wait for the file_sd refresh interval.</li>
          </ul>
        </LabelInfo>
        <UInput
          id="prometheus_reload_url"
          v-model="settings.prometheus_reload_url"
          placeholder="http://127.0.0.1:9090/-/reload"
          class="w-full"
        />
      </div>
      <div>
        <label for="prometheus_module" class="block font-bold mb-3">snmp_exporter module</label>
        <UInput
          id="prometheus_module"
          v-model="settings.prometheus_module"
          placeholder="if_mib"
          class="w-full"
        />
      </div>
      <div>
        <LabelInfo label="snmp_exporter auth" for-id="prometheus_auth">
          <ul>
            <li>
              Name of an <code>auths:</code> entry used when a device has no NetBox
              <code>snmp.community_ro</code>.
            </li>
            <li>A device community is written as its own auth name on that target.</li>
            <li>
              The community string goes to <code>worker.paths.prometheus_auths_file</code>, not into
              Prometheus.
            </li>
          </ul>
        </LabelInfo>
        <UInput
          id="prometheus_auth"
          v-model="settings.prometheus_auth"
          placeholder="public_v2"
          class="w-full"
        />
      </div>
      <DestinationFilterFields :settings="settings" prefix="prometheus">
        <template #ignore-interfaces>
          <div class="mt-1">
            <InfoPopover label="About ignored interfaces">
              <ul>
                <li>
                  A sample is dropped when ifName, ifDescr, or ifAlias matches the whole expression.
                </li>
                <li><code>Vlan.*</code> drops Vlan10.</li>
                <li>It is not stored or alerted.</li>
                <li>
                  The next sync rewrites the <code>factum-if-ignore</code> block in the scrape
                  config.
                </li>
              </ul>
            </InfoPopover>
          </div>
        </template>
      </DestinationFilterFields>
    </template>
  </SettingsFormPage>
</template>
