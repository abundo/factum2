export function slaItems(rows, current) {
  const items = []
  for (const row of rows ?? []) {
    if (!row?.value) continue
    items.push({ label: row.label || row.value, value: row.value })
  }
  if (current && !items.some((item) => item.value === current)) {
    items.push({ label: current, value: current })
  }
  return items
}

export function slaLabel(rows, value) {
  if (!value) return '—'
  return slaItems(rows, value).find((item) => item.value === value)?.label ?? value
}
