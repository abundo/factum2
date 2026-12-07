import { watch } from 'vue'

// Peering keeps every tab mounted, so onMounted runs once and a later visit
// would show the rows from the first load. Call load each time the tab is shown.
export function useReloadWhenActive(active, load, when = () => true) {
  watch(
    active,
    (on) => {
      if (on && when()) load()
    },
    { immediate: true },
  )
}
