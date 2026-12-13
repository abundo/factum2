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

export function getDashboards() {
  return http.get('/monitoring/dashboards').then((res) => res.data)
}

export function getDashboard(id) {
  return http.get(`/monitoring/dashboards/${id}`).then((res) => res.data)
}

export function createDashboard(payload) {
  return http.post('/monitoring/dashboards', payload).then((res) => res.data)
}

export function saveDashboard(id, payload) {
  return http.put(`/monitoring/dashboards/${id}`, payload).then((res) => res.data)
}

export function getResourceDashboard(kind, id) {
  return http.get(`/monitoring/resources/${kind}/${id}/dashboard`).then((res) => res.data)
}

export function getResourceStatus(kind, id) {
  return http.get(`/monitoring/resources/${kind}/${id}/status`).then((res) => res.data)
}

export function getResourceSLA(kind, id, params = {}) {
  return http.get(`/monitoring/resources/${kind}/${id}/sla`, { params }).then((res) => res.data)
}

export function queryMetricsRange(payload) {
  return http.post('/metrics/range', payload).then((res) => res.data)
}

export function exportMetricsCSV(payload) {
  return http
    .post('/metrics/range', { ...payload, format: 'csv' }, { responseType: 'blob' })
    .then((res) => res.data)
}
