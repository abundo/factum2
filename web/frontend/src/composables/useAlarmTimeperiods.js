import { ref } from 'vue'
import { getAlarmTimeperiods } from '@/api/dcim'
import { slaItems, slaLabel } from '@/utils/alarmTimeperiods'

export function useAlarmTimeperiods() {
  const rows = ref([])
  const loading = ref(false)

  function items(current) {
    return slaItems(rows.value, current)
  }

  function label(value) {
    return slaLabel(rows.value, value)
  }

  function load() {
    loading.value = true
    return getAlarmTimeperiods()
      .then((data) => {
        rows.value = data ?? []
      })
      .catch(() => {
        rows.value = []
      })
      .finally(() => {
        loading.value = false
      })
  }

  return { rows, loading, load, items, label }
}
