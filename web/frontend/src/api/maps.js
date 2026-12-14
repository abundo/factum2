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
