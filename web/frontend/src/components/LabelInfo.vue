<script setup>
defineProps({
  label: { type: String, required: true },
  forId: { type: String, default: '' },
  inline: { type: Boolean, default: false },
})
</script>

<template>
  <component
    :is="inline ? 'span' : 'div'"
    class="flex items-center gap-1"
    :class="inline ? '' : 'mb-3'"
  >
    <label v-if="forId" :for="forId" class="font-bold">{{ label }}</label>
    <span v-else class="font-bold">{{ label }}</span>
    <InfoPopover :label="`About ${label}`">
      <slot />
    </InfoPopover>
  </component>
</template>
