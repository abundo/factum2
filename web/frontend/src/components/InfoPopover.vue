<script setup>
defineProps({
  label: { type: String, required: true },
})
</script>

<template>
  <UPopover arrow :content="{ side: 'bottom', align: 'start', sideOffset: 8 }">
    <UButton
      icon="i-lucide-info"
      variant="ghost"
      color="neutral"
      size="xs"
      square
      :aria-label="label"
      :title="label"
    />
    <template #content>
      <p class="m-0 max-w-lg p-3 text-sm text-muted">
        <slot />
      </p>
    </template>
  </UPopover>
</template>
