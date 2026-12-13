<script setup>
import { useToast } from '@nuxt/ui/composables'
import { ref } from 'vue'
import PageFormBar from '@/components/PageFormBar.vue'
import { useSettings } from '@/composables/useSettings'
import PasswordInput from '@/components/PasswordInput.vue'
import { sendTestEmail } from '@/api/settings'

const MAX_LOGO_BYTES = 300 * 1024

const { settings, loading, saving, forbidden, loadError, save } = useSettings()

const toast = useToast()
const testEmailTo = ref('')
const testingEmail = ref(false)
const logoFile = ref(null)

const smtpTlsModeOptions = [
  { label: 'None', value: 'none' },
  { label: 'StartTLS', value: 'starttls' },
  { label: 'TLS', value: 'tls' },
]

const factumTabItems = [
  { label: 'General', value: 'general', slot: 'general' },
  { label: 'Software', value: 'software', slot: 'software' },
  { label: 'Email', value: 'email', slot: 'email' },
]

function onLogoFileChange(file) {
  if (!file) return
  if (file.size > MAX_LOGO_BYTES) {
    toast.add({
      color: 'error',
      title: 'Error',
      description: 'Logo must be smaller than 300 KB.',
      duration: 3000,
    })
    logoFile.value = null
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    settings.brand_logo = reader.result
  }
  reader.readAsDataURL(file)
}

function removeLogo() {
  settings.brand_logo = ''
  logoFile.value = null
}

function fillStorageDefaults() {
  if (!settings.storage_root) settings.storage_root = 'storage_root'
  if (!settings.storage_http_listen) settings.storage_http_listen = ':8088'
  if (!settings.storage_tftp_listen) settings.storage_tftp_listen = ':69'
  if (!settings.storage_sftp_listen) settings.storage_sftp_listen = ':2222'
  if (!settings.storage_sftp_user) settings.storage_sftp_user = 'factum'
}

function onStorageToggle(val) {
  settings.storage_enabled = val
  if (val) fillStorageDefaults()
}

function testEmail() {
  testingEmail.value = true
  sendTestEmail({
    to: testEmailTo.value,
    smtp_host: settings.smtp_host,
    smtp_port: settings.smtp_port,
    smtp_user: settings.smtp_user,
    smtp_pass: settings.smtp_pass,
    smtp_tls_mode: settings.smtp_tls_mode,
    email_sender: settings.email_sender,
  })
    .then((data) => {
      if (data.ok) {
        toast.add({
          color: 'success',
          title: 'Test email sent',
          description: `Sent to ${testEmailTo.value}`,
          duration: 4000,
        })
      } else {
        toast.add({
          color: 'error',
          title: 'Failed to send',
          description: data.error,
          duration: 6000,
        })
      }
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Error',
        description: err.response?.data?.error ?? 'Failed to send test email.',
        duration: 4000,
      })
    })
    .finally(() => {
      testingEmail.value = false
    })
}
</script>

<template>
  <div v-if="forbidden" class="card">
    <UAlert
      color="error"
      variant="subtle"
      title="You need administrator permissions to view settings."
    />
  </div>
  <div v-else-if="loadError" class="card">
    <UAlert color="error" variant="subtle" title="Failed to load settings." />
  </div>
  <div v-else class="card">
    <PageFormBar page title="Factum">
      <UButton
        label="Save"
        icon="i-lucide-check"
        :loading="saving"
        :disabled="loading"
        @click="save"
      />
    </PageFormBar>

    <div v-if="loading" class="flex justify-center p-4">
      <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
    </div>

    <UTabs v-else :items="factumTabItems" default-value="general">
      <template #general>
        <div class="flex flex-col gap-6 py-4">
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.organization_enabled"
              id="organization_enabled"
              @update:model-value="settings.organization_enabled = $event"
            />
            <LabelInfo label="Organization" for-id="organization_enabled" inline>
              <ul>
                <li>Customers, contacts, and sites.</li>
                <li>Off by default.</li>
                <li>Turning it off hides the menu. Data stays.</li>
              </ul>
            </LabelInfo>
          </div>
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.optical_enabled"
              id="optical_enabled"
              @update:model-value="settings.optical_enabled = $event"
            />
            <LabelInfo label="Optical / WDM modeling" for-id="optical_enabled" inline>
              <ul>
                <li>
                  ROADM and transponder inventory, wavelength and dark-fiber paths, maintenance
                  impact.
                </li>
                <li>Off by default. Packet-only sites never see those screens.</li>
              </ul>
            </LabelInfo>
          </div>
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.ipam_enabled"
              id="ipam_enabled"
              @update:model-value="settings.ipam_enabled = $event"
            />
            <LabelInfo label="IP address management" for-id="ipam_enabled" inline>
              <ul>
                <li>Namespaces, VRFs, and prefix allocation.</li>
                <li>Off by default.</li>
                <li>Turning it off hides the UI. IPAM data stays.</li>
              </ul>
            </LabelInfo>
          </div>
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.dns_zones_enabled"
              id="dns_zones_enabled"
              @update:model-value="settings.dns_zones_enabled = $event"
            />
            <LabelInfo label="DNS zone editor" for-id="dns_zones_enabled" inline>
              <ul>
                <li>Zones, DNS templates, SOA templates, and DNSSEC policies.</li>
                <li>Off by default.</li>
                <li>Turning it off hides the UI. DNS data stays.</li>
                <li>Device-record sync stays on Destinations → DNS.</li>
              </ul>
            </LabelInfo>
          </div>
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.native_monitor_enabled"
              id="native_monitor_enabled"
              @update:model-value="settings.native_monitor_enabled = $event"
            />
            <LabelInfo label="Native monitoring (lab)" for-id="native_monitor_enabled" inline>
              <ul>
                <li>Enables factum2-monitor SNMP IF-MIB collection into Victoria.</li>
                <li>Weathermaps prefer native series when present; Prometheus remains the fallback.</li>
                <li>Off by default. Lab only until production enablement.</li>
              </ul>
            </LabelInfo>
          </div>
          <UFormField
            v-if="settings.native_monitor_enabled"
            label="VictoriaMetrics URL"
            help="Base URL for write and PromQL (e.g. http://127.0.0.1:18428). Lab compose publishes 18428."
            class="w-full max-w-xl"
          >
            <UInput id="victoria_metrics_url" v-model="settings.victoria_metrics_url" class="w-full" />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled"
            label="Series budget per device"
            help="Max IF-MIB series written per poll. Overflow is dropped and counted."
            class="w-full max-w-xs"
          >
            <UInput
              id="native_monitor_series_budget"
              v-model.number="settings.native_monitor_series_budget"
              type="number"
              class="w-full"
            />
          </UFormField>
          <div v-if="settings.native_monitor_enabled" class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.active_checks_enabled"
              id="active_checks_enabled"
              @update:model-value="settings.active_checks_enabled = $event"
            />
            <LabelInfo label="Active checks (lab)" for-id="active_checks_enabled" inline>
              <ul>
                <li>ICMP, TCP, HTTP/TLS, DNS, and allowlisted Nagios plugins.</li>
                <li>Results are per collector perspective; stale ≠ down.</li>
                <li>Off by default. Requires native monitoring.</li>
              </ul>
            </LabelInfo>
          </div>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.active_checks_enabled"
            label="Plugin allowlist dirs"
            help="Colon-separated absolute directories for Nagios-compatible plugins (e.g. /usr/lib/nagios/plugins). Empty disables plugins."
            class="w-full max-w-xl"
          >
            <UInput id="active_check_plugin_dirs" v-model="settings.active_check_plugin_dirs" class="w-full" />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.active_checks_enabled"
            label="Stale after (seconds)"
            help="Mark perspective state stale when collector heartbeat is older than this. Does not mean down."
            class="w-full max-w-xs"
          >
            <UInput
              id="active_check_stale_after_seconds"
              v-model.number="settings.active_check_stale_after_seconds"
              type="number"
              class="w-full"
            />
          </UFormField>
          <div v-if="settings.native_monitor_enabled" class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.native_alerts_enabled"
              id="native_alerts_enabled"
              @update:model-value="settings.native_alerts_enabled = $event"
            />
            <LabelInfo label="Native alerts (lab)" for-id="native_alerts_enabled" inline>
              <ul>
                <li>Soft/hard hysteresis → incidents. Off by default.</li>
                <li>Shows Incidents in the menu when on. Lab only.</li>
              </ul>
            </LabelInfo>
          </div>
          <div
            v-if="settings.native_monitor_enabled && settings.native_alerts_enabled"
            class="flex items-center gap-2"
          >
            <USwitch
              :model-value="!!settings.native_notifications_enabled"
              id="native_notifications_enabled"
              @update:model-value="settings.native_notifications_enabled = $event"
            />
            <LabelInfo label="Native notifications (lab)" for-id="native_notifications_enabled" inline>
              <ul>
                <li>Outbox email/webhook delivery. Off by default.</li>
                <li>Dual-run: only cutover sites (or owner=native) may notify.</li>
                <li>Never enable alongside Icinga for the same fingerprint.</li>
              </ul>
            </LabelInfo>
          </div>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_alerts_enabled"
            label="Hard after (soft count)"
            help="Consecutive non-OK soft observations before hard PROBLEM. Default 3."
            class="w-full max-w-xs"
          >
            <UInput
              id="alert_hard_after"
              v-model.number="settings.alert_hard_after"
              type="number"
              class="w-full"
            />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_alerts_enabled"
            label="OK hard after"
            help="Consecutive OK soft observations before hard recovery. Default 1."
            class="w-full max-w-xs"
          >
            <UInput
              id="alert_ok_hard_after"
              v-model.number="settings.alert_ok_hard_after"
              type="number"
              class="w-full"
            />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_alerts_enabled"
            label="Notification owner"
            help="Dual-run default: icinga | native | none. Cutover sites below override to native."
            class="w-full max-w-xs"
          >
            <UInput id="notification_owner" v-model="settings.notification_owner" class="w-full" />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_alerts_enabled"
            label="Cutover sites / hostgroups"
            help="Comma or newline list. When non-empty, native owns notifications only for matching Factum sites or Icinga hostgroups."
            class="w-full max-w-xl"
          >
            <UTextarea id="notification_cutover_sites" v-model="settings.notification_cutover_sites" class="w-full" :rows="2" />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_notifications_enabled"
            label="Notification email to"
            help="Recipients for native PROBLEM/RECOVERY/ACK (comma or newline). Uses Factum SMTP settings."
            class="w-full max-w-xl"
          >
            <UTextarea id="notification_email_to" v-model="settings.notification_email_to" class="w-full" :rows="2" />
          </UFormField>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_notifications_enabled"
            label="Notification webhook URL"
            help="POST JSON payloads. Receivers should dedupe on X-Factum-Delivery-Key (at-least-once)."
            class="w-full max-w-xl"
          >
            <UInput id="notification_webhook_url" v-model="settings.notification_webhook_url" class="w-full" />
          </UFormField>
          <div v-if="settings.native_monitor_enabled" class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.native_dashboards_enabled"
              id="native_dashboards_enabled"
              @update:model-value="settings.native_dashboards_enabled = $event"
            />
            <LabelInfo label="Native dashboards (lab)" for-id="native_dashboards_enabled" inline>
              <ul>
                <li>Resource graphs, custom dashboards, and SLA from hard-state intervals. Off by default.</li>
                <li>Charts use Apache ECharts (vue-echarts). Not Grafana import parity.</li>
                <li>Native history starts at SLA cutover below; no legacy import or in-product legacy history links.</li>
              </ul>
            </LabelInfo>
          </div>
          <UFormField
            v-if="settings.native_monitor_enabled && settings.native_dashboards_enabled"
            label="SLA history starts at (UTC)"
            help="RFC3339 cutover instant (e.g. 2026-12-13T00:00:00Z). Empty = gaps labeled until set. Pre-cutover is out of scope."
            class="w-full max-w-md"
          >
            <UInput
              id="sla_history_starts_at"
              v-model="settings.sla_history_starts_at"
              placeholder="2026-12-13T00:00:00Z"
              class="w-full"
            />
          </UFormField>
          <div>
            <LabelInfo label="Header logo">
              <ul>
                <li>Shown to the right of the Factum wordmark.</li>
                <li>Optional. Max 300 KB.</li>
              </ul>
            </LabelInfo>
            <div class="flex items-center gap-3">
              <img
                v-if="settings.brand_logo"
                :src="settings.brand_logo"
                alt=""
                class="h-8 w-auto max-w-40 rounded object-contain border border-default"
              />
              <UFileUpload
                v-model="logoFile"
                accept="image/*"
                icon="i-lucide-image"
                label="Upload logo"
                variant="button"
                @update:model-value="onLogoFileChange"
              />
              <UButton
                v-if="settings.brand_logo"
                label="Remove"
                icon="i-lucide-x"
                variant="ghost"
                color="neutral"
                size="sm"
                @click="removeLogo"
              />
            </div>
          </div>
          <div>
            <LabelInfo label="Header text" for-id="brand_text">
              <ul>
                <li>Optional label next to the header logo.</li>
                <li>AbundoPortal can show the same branding.</li>
              </ul>
            </LabelInfo>
            <UInput
              id="brand_text"
              v-model="settings.brand_text"
              maxlength="80"
              placeholder="e.g. Acme Energy"
              class="w-full"
            />
          </div>
          <div>
            <label for="factum_api_token" class="block font-bold mb-3">API token</label>
            <PasswordInput id="factum_api_token" v-model="settings.factum_api_token" />
          </div>
          <div>
            <label for="default_domain" class="block font-bold mb-3">Default domain</label>
            <UInput id="default_domain" v-model="settings.default_domain" class="w-full" />
          </div>
          <div>
            <LabelInfo label="Public URL" for-id="public_base_url">
              <ul>
                <li>Used for absolute links in mail, such as password reset.</li>
                <li>Blank uses the host of the incoming request.</li>
                <li>Set the HTTPS address when the GUI is behind a reverse proxy.</li>
              </ul>
            </LabelInfo>
            <UInput
              id="public_base_url"
              v-model="settings.public_base_url"
              placeholder="https://factum.example.com"
              class="w-full"
            />
          </div>
          <div>
            <LabelInfo label="Job history to keep" for-id="job_history_keep">
              <ul>
                <li>
                  Newest finished jobs kept when housekeeping runs, including their log lines.
                </li>
                <li>0 means 50, the same as the job history list.</li>
                <li>Unfinished jobs are never deleted.</li>
                <li>Housekeeping does not run by itself. Schedule it on the Scheduler page.</li>
              </ul>
            </LabelInfo>
            <UInputNumber
              id="job_history_keep"
              v-model="settings.job_history_keep"
              :min="0"
              :format-options="{ useGrouping: false }"
              class="w-full"
            />
          </div>
        </div>
      </template>

      <template #software>
        <div class="flex flex-col gap-6 py-4">
          <div class="flex items-center gap-2">
            <USwitch
              :model-value="!!settings.storage_enabled"
              id="storage_enabled"
              @update:model-value="onStorageToggle"
            />
            <LabelInfo label="Software repository" for-id="storage_enabled" inline>
              <ul>
                <li>Images for routers and switches. Off by default.</li>
                <li>Files live on the factum2-storage host, this primary or a worker.</li>
                <li>Turning it off hides the UI. Files stay.</li>
              </ul>
            </LabelInfo>
          </div>
          <div>
            <LabelInfo label="Repository directory" for-id="storage_root">
              <ul>
                <li><code>worker.paths</code> name. Blank uses <code>storage_root</code>.</li>
                <li>The directory is only in the storage host's worker YAML.</li>
              </ul>
            </LabelInfo>
            <UInput
              id="storage_root"
              v-model="settings.storage_root"
              placeholder="storage_root"
              class="w-full"
            />
          </div>
          <div>
            <LabelInfo label="HTTP listen" for-id="storage_http_listen">
              <ul>
                <li>Device-facing HTTP. Empty disables it.</li>
                <li>Devices must be able to reach this address.</li>
              </ul>
            </LabelInfo>
            <UInput
              id="storage_http_listen"
              v-model="settings.storage_http_listen"
              placeholder=":8088"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_http_url" class="block font-bold mb-3">HTTP URL (devices)</label>
            <UInput
              id="storage_http_url"
              v-model="settings.storage_http_url"
              placeholder="http://10.0.0.5:8088"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_tftp_listen" class="block font-bold mb-3">TFTP listen</label>
            <UInput
              id="storage_tftp_listen"
              v-model="settings.storage_tftp_listen"
              placeholder=":69"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_tftp_host" class="block font-bold mb-3">TFTP host (devices)</label>
            <UInput
              id="storage_tftp_host"
              v-model="settings.storage_tftp_host"
              placeholder="10.0.0.5"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_sftp_listen" class="block font-bold mb-3">SFTP/SCP listen</label>
            <UInput
              id="storage_sftp_listen"
              v-model="settings.storage_sftp_listen"
              placeholder=":2222"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_sftp_host" class="block font-bold mb-3">SFTP host (devices)</label>
            <UInput
              id="storage_sftp_host"
              v-model="settings.storage_sftp_host"
              placeholder="10.0.0.5:2222"
              class="w-full"
            />
          </div>
          <div>
            <label for="storage_sftp_user" class="block font-bold mb-3">SFTP user</label>
            <UInput id="storage_sftp_user" v-model="settings.storage_sftp_user" class="w-full" />
          </div>
          <div>
            <label for="storage_sftp_password" class="block font-bold mb-3">SFTP password</label>
            <PasswordInput id="storage_sftp_password" v-model="settings.storage_sftp_password" />
          </div>
        </div>
      </template>

      <template #email>
        <div class="flex flex-col gap-6 py-4">
          <div>
            <label for="smtp_host" class="block font-bold mb-3">SMTP host</label>
            <UInput id="smtp_host" v-model="settings.smtp_host" class="w-full" />
          </div>
          <div>
            <label for="smtp_port" class="block font-bold mb-3">SMTP port</label>
            <UInputNumber
              id="smtp_port"
              v-model="settings.smtp_port"
              :format-options="{ useGrouping: false }"
              class="w-full"
            />
          </div>
          <div>
            <label for="smtp_user" class="block font-bold mb-3">SMTP user</label>
            <UInput id="smtp_user" v-model="settings.smtp_user" class="w-full" />
          </div>
          <div>
            <label for="smtp_pass" class="block font-bold mb-3">SMTP password</label>
            <PasswordInput id="smtp_pass" v-model="settings.smtp_pass" />
          </div>
          <div>
            <label for="smtp_tls_mode" class="block font-bold mb-3">TLS mode</label>
            <USelect
              id="smtp_tls_mode"
              v-model="settings.smtp_tls_mode"
              :items="smtpTlsModeOptions"
              class="w-full"
            />
          </div>
          <div>
            <label for="email_sender" class="block font-bold mb-3">Sender (From) address</label>
            <UInput id="email_sender" v-model="settings.email_sender" class="w-full" />
          </div>
          <div>
            <label for="test_email_to" class="block font-bold mb-3">To:</label>
            <UTextarea
              id="test_email_to"
              v-model="testEmailTo"
              :rows="2"
              placeholder="One address per line"
              class="w-full"
            />
          </div>
          <div>
            <UButton
              label="Send test email"
              icon="i-lucide-send"
              color="neutral"
              :loading="testingEmail"
              :disabled="loading || !testEmailTo.trim()"
              @click="testEmail"
            />
          </div>
        </div>
      </template>
    </UTabs>
  </div>
</template>
