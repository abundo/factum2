// Shared prefix-forest ordering and row labels for the IPAM page and the
// address picker. Sibling order is namespaces, then VRFs, then prefixes.

function splitHextets(s) {
  if (!s) return []
  const parts = s.split(':')
  const out = []
  for (const p of parts) {
    if (!/^[0-9a-f]{1,4}$/i.test(p)) return null
    out.push(parseInt(p, 16))
  }
  return out
}

function parseIpv6(addr) {
  const lower = addr.toLowerCase()
  if (lower.includes('.')) return null
  const dbl = lower.indexOf('::')
  if (dbl >= 0) {
    if (lower.indexOf('::', dbl + 2) !== -1) return null
    const left = splitHextets(lower.slice(0, dbl))
    const right = splitHextets(lower.slice(dbl + 2))
    if (!left || !right) return null
    const missing = 8 - left.length - right.length
    if (missing < 0) return null
    return [...left, ...Array(missing).fill(0), ...right]
  }
  const parts = splitHextets(lower)
  if (!parts || parts.length !== 8) return null
  return parts
}

// Parse "10.1.0.0/16" / "2001:db8::/32" into a comparable key. Null if the
// title is not a CIDR (namespace / VRF rows).
export function parseCidr(s) {
  if (!s || typeof s !== 'string') return null
  const slash = s.lastIndexOf('/')
  if (slash < 0) return null
  const addr = s.slice(0, slash).trim()
  const bits = Number(s.slice(slash + 1))
  if (!Number.isInteger(bits) || bits < 0) return null
  if (addr.includes('.')) {
    const parts = addr.split('.')
    if (parts.length !== 4 || bits > 32) return null
    let value = 0n
    for (const part of parts) {
      if (!/^\d{1,3}$/.test(part)) return null
      const n = Number(part)
      if (n > 255) return null
      value = (value << 8n) + BigInt(n)
    }
    return { family: 4, bits, value }
  }
  const hextets = parseIpv6(addr)
  if (!hextets || bits > 128) return null
  let value = 0n
  for (const h of hextets) value = (value << 16n) + BigInt(h)
  return { family: 6, bits, value }
}

export function nodeKind(n) {
  return n?.data?.kind || n?.kind || n?.type || ''
}

function isPrefixNode(n) {
  const kind = nodeKind(n)
  return kind === 'allocated' || kind === 'pool'
}

// Longest-prefix-match order: IPv4 before IPv6, then network address,
// then longer prefix first (more specific wins on the same network).
function compareLpm(a, b) {
  if (a.family !== b.family) return a.family - b.family
  if (a.value < b.value) return -1
  if (a.value > b.value) return 1
  return b.bits - a.bits
}

function nodeSortGroup(n) {
  const kind = nodeKind(n)
  if (kind === 'vrf') return 1
  if (isPrefixNode(n)) return 2
  return 0
}

function compareTreeNodes(a, b) {
  const group = nodeSortGroup(a) - nodeSortGroup(b)
  if (group !== 0) return group
  if (isPrefixNode(a)) {
    const ap = parseCidr(a.title)
    const bp = parseCidr(b.title)
    if (ap && bp) return compareLpm(ap, bp)
    if (ap) return -1
    if (bp) return 1
    return (a.title || '').localeCompare(b.title || '')
  }
  return (a.title || '').localeCompare(b.title || '', undefined, { sensitivity: 'base' })
}

export function sortPrefixNodes(nodes) {
  if (!Array.isArray(nodes) || nodes.length < 2) return nodes ?? []
  return nodes.slice().sort(compareTreeNodes)
}

export function toWbNode(n) {
  const node = {
    key: n.key,
    title: n.title,
    lazy: !!n.lazy,
    expanded: !!n.expanded,
    type: n.type,
    ...n.data,
  }
  if (Array.isArray(n.children) && n.children.length) {
    node.children = sortPrefixNodes(n.children.map(toWbNode))
  } else if (!n.lazy) {
    node.children = []
  }
  return node
}

export function toWbForest(rows) {
  return sortPrefixNodes((rows ?? []).map(toWbNode))
}

export function nodePayload(node) {
  if (!node) return null
  return {
    key: node.key,
    title: node.title,
    type: node.type,
    ...node.data,
  }
}

// Ancestor keys of an allocated prefix in a search result. Revealing these
// keys expands the full tree to that prefix without replacing the forest
// with the search result.
export function allocatedAncestorKeys(rows, prefixId) {
  const want = Number(prefixId) || 0
  if (!want) return []
  let found = null
  const walk = (nodes, ancestors) => {
    for (const n of nodes || []) {
      const data = n.data || {}
      const kind = data.kind || n.kind || n.type
      const id = Number(data.prefix_id || data.id) || 0
      if (kind === 'allocated' && id === want) {
        found = ancestors
        return true
      }
      if (n.key && walk(n.children, [...ancestors, n.key])) return true
    }
    return false
  }
  walk(rows, [])
  return found || []
}

export function kindLabel(kind) {
  switch (kind) {
    case 'namespace':
      return 'Namespace'
    case 'pool':
      return 'Allowed'
    case 'vrf':
      return 'VRF'
    case 'allocated':
      return 'Prefix'
    default:
      return kind || ''
  }
}

// Keep the IPAM shape: namespace rows, extra VRF rows, and the default
// VRF's prefixes beside those VRFs. vrfName '' is the default VRF.
export function filterForestByVrf(nodes, vrfName) {
  const want = String(vrfName ?? '')
    .trim()
    .toLowerCase()
  const wantDefault = want === ''
  const out = []
  for (const n of nodes || []) {
    const kind = nodeKind(n)
    if (kind === 'namespace') {
      const kids = filterForestByVrf(n.children || [], vrfName)
      if (!kids.length) continue
      out.push({ ...n, children: kids })
      continue
    }
    if (kind === 'vrf') {
      const name = String(n.data?.vrf_name || n.title || '')
        .trim()
        .toLowerCase()
      if (!wantDefault && name === want) out.push(n)
      continue
    }
    if (wantDefault && (kind === 'allocated' || kind === 'pool')) out.push(n)
  }
  return out
}
