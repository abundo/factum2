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
      @click.stop
      @pointerdown.stop
    />
    <template #content>
      <div
        class="max-w-lg space-y-2 p-3 text-sm text-muted [&_li+li]:mt-1 [&_ol]:m-0 [&_ol]:list-decimal [&_ol]:ps-4 [&_p]:m-0 [&_ul]:m-0 [&_ul]:list-disc [&_ul]:ps-4"
      >
        <slot />
      </div>
    </template>
  </UPopover>
</template>
