import http from './http'

export function getMaps() {
  return http.get('/maps').then((res) => res.data)
}

export function createMap(payload) {
  return http.post('/maps', payload).then((res) => res.data)
}

export function getMap(id) {
  return http.get(`/maps/${id}`).then((res) => res.data)
}

export function saveMap(id, payload) {
  return http.put(`/maps/${id}`, payload).then((res) => res.data)
}

/** Live utilization/status snapshot (poll). Never stored in map layout JSON. */
export function getMapState(id) {
  return http.get(`/maps/${id}/state`).then((res) => res.data)
}
