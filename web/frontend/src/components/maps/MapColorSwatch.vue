<script setup>
/**
 * Nuxt UI ColorPicker in a popover (docs “As a color chooser”).
 * Color applies as you adjust; pointer-up closes the popup.
 * https://ui.nuxt.com/docs/components/color-picker
 */
import { computed, ref, watch } from 'vue'

const props = defineProps({
  modelValue: { type: String, default: '' },
  fallback: { type: String, default: '#64748b' },
  clearable: { type: Boolean, default: true },
})

const emit = defineEmits(['update:modelValue'])

const open = ref(false)
const draft = ref('')
const touched = ref(false)

const display = computed(() => {
  const v = (props.modelValue || '').trim()
  return v || props.fallback
})

const hasCustom = computed(() => !!(props.modelValue || '').trim())

watch(open, (isOpen) => {
  if (isOpen) {
    draft.value = (props.modelValue || '').trim() || props.fallback
    touched.value = false
  }
})

watch(
  () => props.modelValue,
  (v) => {
    if (!open.value) return
    const next = (v || '').trim() || props.fallback
    if (next !== draft.value) draft.value = next
  },
)

function onColorUpdate(v) {
  const hex = (v || '').trim()
  if (!hex) return
  draft.value = hex
  touched.value = true
  emit('update:modelValue', hex)
}

function onPickerPointerUp() {
  if (!touched.value) return
  open.value = false
  touched.value = false
}

function clear() {
  emit('update:modelValue', '')
  open.value = false
  touched.value = false
}
</script>

<template>
  <div class="flex items-center gap-2">
    <UPopover v-model:open="open" :content="{ side: 'bottom', align: 'start', sideOffset: 6 }">
      <button
        type="button"
        class="nodrag nopan flex h-8 w-10 items-center justify-center rounded border border-default p-0.5"
        :title="hasCustom ? display : `Default (${fallback})`"
      >
        <span
          class="block h-full w-full rounded-sm border border-default/60"
          :style="{ backgroundColor: display }"
        />
      </button>
      <template #content>
        <div class="p-2" @pointerup="onPickerPointerUp">
          <UColorPicker
            :model-value="draft"
            format="hex"
            size="sm"
            class="p-0"
            @update:model-value="onColorUpdate"
          />
          <div v-if="clearable" class="mt-2 flex justify-end">
            <UButton size="xs" variant="ghost" color="neutral" label="Clear" @click="clear" />
          </div>
        </div>
      </template>
    </UPopover>
  </div>
</template>
