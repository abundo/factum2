import http from './http'

export function getIncidents(params = {}) {
  return http.get('/monitoring/incidents', { params }).then((res) => res.data)
}

export function getIncident(id) {
  return http.get(`/monitoring/incidents/${id}`).then((res) => res.data)
}

export function ackIncident(id, reason) {
  return http.post(`/monitoring/incidents/${id}/ack`, { reason }).then((res) => res.data)
}

export function getSilences() {
  return http.get('/monitoring/silences').then((res) => res.data)
}

export function createSilence(payload) {
  return http.post('/monitoring/silences', payload).then((res) => res.data)
}

export function getOutbox(params = {}) {
  return http.get('/monitoring/outbox', { params }).then((res) => res.data)
}
