<script setup>
// ConfirmDialog: Yes/No (default) or custom actions from useConfirm.
// Mounted once in App.vue. z-index keeps this above a form's modal.
import { useConfirm } from '@/composables/useConfirm'

const { state, done } = useConfirm()
const ui = { overlay: 'z-[60]', content: 'z-[60]' }

function dismiss() {
  done(false)
}
</script>

<template>
  <UModal
    :open="state.open"
    :title="state.title"
    :ui="ui"
    :dismissible="false"
    @update:open="(o) => o || dismiss()"
  >
    <template #body>
      <p class="text-sm">{{ state.message }}</p>
      <p v-if="state.detail" class="mt-2 text-sm text-muted">{{ state.detail }}</p>
    </template>
    <template #footer>
      <div v-if="state.actions?.length" class="flex w-full justify-end gap-2">
        <UButton
          v-for="(a, i) in state.actions"
          :key="a.key"
          :color="a.color || 'neutral'"
          :variant="a.variant || 'outline'"
          :autofocus="i === 0"
          @click="done(a.key)"
        >
          {{ a.label }}
        </UButton>
      </div>
      <div v-else class="flex w-full justify-end gap-2">
        <UButton color="neutral" variant="outline" autofocus @click="done(false)">No</UButton>
        <UButton color="error" @click="done(true)">Yes</UButton>
      </div>
    </template>
  </UModal>
</template>
