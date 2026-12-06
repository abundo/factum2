import http from './http'

export function listPrefixLists() {
  return http.get('/peering/prefix-lists').then((res) => res.data)
}
export function getPrefixList(id) {
  return http.get(`/peering/prefix-lists/${id}`).then((res) => res.data)
}
export function createPrefixList(payload) {
  return http.post('/peering/prefix-lists', payload).then((res) => res.data)
}
export function updatePrefixList(id, payload) {
  return http.put(`/peering/prefix-lists/${id}`, payload).then((res) => res.data)
}
export function deletePrefixList(id) {
  return http.delete(`/peering/prefix-lists/${id}`)
}
export function replacePrefixEntries(id, entries) {
  return http.put(`/peering/prefix-lists/${id}/entries`, { entries })
}
export function fetchPrefixList(id) {
  return http.post(`/peering/prefix-lists/${id}/fetch`).then((res) => res.data)
}
export function withdrawPrefixList(id) {
  return http.post(`/peering/prefix-lists/${id}/withdraw`).then((res) => res.data)
}
export function driftPrefixList(id, payload) {
  return http.post(`/peering/prefix-lists/${id}/drift`, payload ?? {}).then((res) => res.data)
}
export function listPeeringChanges(state) {
  const query = state ? `?state=${encodeURIComponent(state)}` : ''
  return http.get(`/peering/changes${query}`).then((res) => res.data)
}
export function acceptPeeringChange(id) {
  return http.post(`/peering/changes/${id}/accept`)
}
export function rejectPeeringChange(id) {
  return http.post(`/peering/changes/${id}/reject`)
}

export function listRouteMaps() {
  return http.get('/peering/route-maps').then((res) => res.data)
}
export function getRouteMap(id) {
  return http.get(`/peering/route-maps/${id}`).then((res) => res.data)
}
export function createRouteMap(payload) {
  return http.post('/peering/route-maps', payload).then((res) => res.data)
}
export function updateRouteMap(id, payload) {
  return http.put(`/peering/route-maps/${id}`, payload).then((res) => res.data)
}
export function deleteRouteMap(id) {
  return http.delete(`/peering/route-maps/${id}`)
}
export function replaceRouteMapClauses(id, clauses) {
  return http.put(`/peering/route-maps/${id}/clauses`, { clauses })
}

export function listRelationshipPolicies() {
  return http.get('/peering/relationship-policies').then((res) => res.data)
}
export function putRelationshipPolicies(policies) {
  return http.put('/peering/relationship-policies', { policies })
}

export function listLocalAS() {
  return http.get('/peering/local-as').then((res) => res.data)
}
export function createLocalAS(payload) {
  return http.post('/peering/local-as', payload).then((res) => res.data)
}
export function updateLocalAS(id, payload) {
  return http.put(`/peering/local-as/${id}`, payload).then((res) => res.data)
}
export function deleteLocalAS(id) {
  return http.delete(`/peering/local-as/${id}`)
}

export function listRouters() {
  return http.get('/peering/routers').then((res) => res.data)
}
export function createRouter(payload) {
  return http.post('/peering/routers', payload).then((res) => res.data)
}
export function updateRouter(id, payload) {
  return http.put(`/peering/routers/${id}`, payload).then((res) => res.data)
}
export function deleteRouter(id) {
  return http.delete(`/peering/routers/${id}`)
}

export function listTables() {
  return http.get('/peering/tables').then((res) => res.data)
}
export function createTable(payload) {
  return http.post('/peering/tables', payload).then((res) => res.data)
}
export function updateTable(id, payload) {
  return http.put(`/peering/tables/${id}`, payload).then((res) => res.data)
}
export function deleteTable(id) {
  return http.delete(`/peering/tables/${id}`)
}

export function listIX() {
  return http.get('/peering/ix').then((res) => res.data)
}
export function createIX(payload) {
  return http.post('/peering/ix', payload).then((res) => res.data)
}
export function updateIX(id, payload) {
  return http.put(`/peering/ix/${id}`, payload).then((res) => res.data)
}
export function deleteIX(id) {
  return http.delete(`/peering/ix/${id}`)
}
export function listIXLANs(id) {
  return http.get(`/peering/ix/${id}/lans`).then((res) => res.data)
}
export function createIXLAN(id, payload) {
  return http.post(`/peering/ix/${id}/lans`, payload).then((res) => res.data)
}
export function deleteIXLAN(id) {
  return http.delete(`/peering/ix-lans/${id}`)
}
export function listIXAttachments(id) {
  return http.get(`/peering/ix-lans/${id}/attachments`).then((res) => res.data)
}
export function createIXAttachment(id, payload) {
  return http.post(`/peering/ix-lans/${id}/attachments`, payload).then((res) => res.data)
}
export function deleteIXAttachment(id) {
  return http.delete(`/peering/ix-attachments/${id}`)
}

export function listPNIs() {
  return http.get('/peering/pnis').then((res) => res.data)
}
export function createPNI(payload) {
  return http.post('/peering/pnis', payload).then((res) => res.data)
}
export function updatePNI(id, payload) {
  return http.put(`/peering/pnis/${id}`, payload).then((res) => res.data)
}
export function deletePNI(id) {
  return http.delete(`/peering/pnis/${id}`)
}

export function listGroups() {
  return http.get('/peering/groups').then((res) => res.data)
}
export function createGroup(payload) {
  return http.post('/peering/groups', payload).then((res) => res.data)
}
export function updateGroup(id, payload) {
  return http.put(`/peering/groups/${id}`, payload).then((res) => res.data)
}
export function deleteGroup(id) {
  return http.delete(`/peering/groups/${id}`)
}

export function listSessions(params) {
  return http.get('/peering/sessions', { params }).then((res) => res.data)
}
export function createSession(payload) {
  return http.post('/peering/sessions', payload).then((res) => res.data)
}
export function updateSession(id, payload) {
  return http.put(`/peering/sessions/${id}`, payload).then((res) => res.data)
}
export function deleteSession(id, params) {
  return http.delete(`/peering/sessions/${id}`, { params })
}

export function listFetchSources() {
  return http.get('/peering/fetch-sources').then((res) => res.data)
}
export function saveFetchSources(sources) {
  return http.put('/peering/fetch-sources', { sources }).then((res) => res.data)
}

export function listSpoofACLs() {
  return http.get('/peering/spoof-acls').then((res) => res.data)
}
export function createSpoofACL(payload) {
  return http.post('/peering/spoof-acls', payload).then((res) => res.data)
}
export function updateSpoofACL(id, payload) {
  return http.put(`/peering/spoof-acls/${id}`, payload).then((res) => res.data)
}
export function deleteSpoofACL(id) {
  return http.delete(`/peering/spoof-acls/${id}`)
}

export function listCandidates() {
  return http.get('/peering/candidates').then((res) => res.data)
}
export function refreshPeeringDB() {
  return http.post('/peering/peeringdb/refresh').then((res) => res.data)
}
export function acceptCandidate(id, payload) {
  return http.post(`/peering/candidates/${id}/accept`, payload).then((res) => res.data)
}
export function dismissCandidate(id) {
  return http.post(`/peering/candidates/${id}/dismiss`)
}
