<script setup>
import { computed, useAttrs } from 'vue'
import OriginalTable from '@nuxt/ui/components/Table.vue'
import { localeSortingFn } from '@/utils/sort'

defineOptions({ name: 'UTable', inheritAttrs: false })

const attrs = useAttrs()

// Every list table sorts text with the signed-in user's language. A column
// that passes its own sortingFn still wins.
const forwarded = computed(() => {
  const extra = attrs.defaultColumn ?? {}
  return {
    ...attrs,
    defaultColumn: { sortingFn: localeSortingFn, ...extra },
  }
})
</script>

<template>
  <OriginalTable v-bind="forwarded">
    <template v-for="(_, name) in $slots" #[name]="slotProps">
      <slot :name="name" v-bind="slotProps || {}" />
    </template>
  </OriginalTable>
</template>
