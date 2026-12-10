<script setup>
import DestinationFilterFields from '@/components/DestinationFilterFields.vue'
import SettingsFormPage from '@/components/SettingsFormPage.vue'
</script>

<template>
  <SettingsFormPage title="Common">
    <template #info>
      <InfoPopover label="About common lists">
        <ul>
          <li>Defaults for DNS, Icinga, LibreNMS, Oxidized, and Prometheus.</li>
          <li>A destination uses its own list when that list has an entry.</li>
          <li>An empty destination list uses this one.</li>
          <li>Devices, models, platforms, and manufacturers: one name per line.</li>
          <li>Interfaces and roles: one regular expression per line, matched whole.</li>
          <li>A matching interface is omitted from DNS, Icinga, and Prometheus.</li>
          <li>LibreNMS turns alerting off for a matching interface.</li>
          <li>Roles include a device for DNS, Icinga, Oxidized, and Prometheus.</li>
          <li>An empty role list includes every role.</li>
          <li>LibreNMS uses the role list to turn interface alerting on.</li>
        </ul>
      </InfoPopover>
    </template>
    <template #default="{ settings }">
      <DestinationFilterFields :settings="settings" prefix="common" />
    </template>
  </SettingsFormPage>
</template>
