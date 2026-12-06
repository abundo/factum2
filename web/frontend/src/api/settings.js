import http from './http'

export function getSettings() {
  return http.get('/admin/settings').then((res) => res.data)
}

export function updateSettings(payload) {
  return http.put('/admin/settings', payload).then((res) => res.data)
}

export function sendTestEmail(payload) {
  return http.post('/admin/settings/test-email', payload).then((res) => res.data)
}

export function getPeeringSettings() {
  return http.get('/admin/peering-settings').then((res) => res.data)
}

export function savePeeringSettings(payload) {
  return http.put('/admin/peering-settings', payload).then((res) => res.data)
}
