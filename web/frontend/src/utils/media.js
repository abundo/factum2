export function mediaSrc(src) {
  const value = (src || '').trim()
  if (!value) return ''
  return `/api/dcim/media?src=${encodeURIComponent(value)}`
}
