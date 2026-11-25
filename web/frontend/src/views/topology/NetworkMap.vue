<script setup>
import { MapboxOverlay } from '@deck.gl/mapbox'
import { ArcLayer, ScatterplotLayer, TextLayer } from '@deck.gl/layers'
import {
  FullscreenControl,
  Map as MaplibreMap,
  Marker,
  NavigationControl,
  setWorkerUrl,
} from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { useToast } from '@nuxt/ui/composables'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  assignDeviceLocation,
  assignSiteLocation,
  getTopology,
  getTopologyDevices,
  reverseGeocode,
  searchPlaces,
} from '@/api/topology'
import { useAuthStore } from '@/stores/auth'
import {
  SITE_DETAIL_ZOOM,
  SITE_OPEN_ZOOM,
  aggregateBySite,
  applyLaidOutEndpoints,
  clusterModeForZoom,
  siteRingRadiusDeg,
  siteRingRadiusPx,
} from '@/utils/mapClusters'
import SiteAssignPanel from './SiteAssignPanel.vue'

const toast = useToast()
const authStore = useAuthStore()

// Role filter, remembered per-browser (not per-user account - the map has
// no server-side per-user settings store) so it survives reloads.
const DEFAULT_ROLES_STORAGE_KEY = 'networkMap.defaultRoles'

function readDefaultRoles() {
  try {
    const raw = localStorage.getItem(DEFAULT_ROLES_STORAGE_KEY)
    return raw ? JSON.parse(raw) : null
  } catch {
    return null
  }
}

// OpenFreeMap Liberty: OpenStreetMap vector tiles with buildings, streets,
// and points of interest. No API key. Needs outbound access to
// tiles.openfreemap.org. MapLibre shows the style's attribution.
const BASEMAP_STYLE = 'https://tiles.openfreemap.org/styles/liberty'

// Vite/Rolldown doesn't statically detect maplibre-gl's internal
// `new Worker(new URL('./maplibre-gl-worker.mjs', import.meta.url))` the
// way Rollup/webpack do, so that worker chunk never gets emitted into the
// build - the default worker URL 404s (falling through to the SPA's HTML
// fallback, which the browser then rejects as a module script with a
// MIME-type error) and the map silently never leaves its "loading" state.
// Point it instead at a copy of the same file served as a plain static
// asset (see package.json's predev/prebuild scripts) - that copy must
// keep maplibre-gl-shared.mjs alongside it, since the worker file's own
// (unprocessed, relative) `import ... from "./maplibre-gl-shared.mjs"`
// resolves against wherever it's served from, not the Vite build graph.
setWorkerUrl('/maplibre-gl-worker.mjs')

const mapContainer = ref(null)
const mapWrap = ref(null)
const loading = ref(true)
const error = ref(null)
const selected = ref(null)
const hoverInfo = ref(null)

const assignMode = ref(false)
const allDevices = ref([])
const allDevicesLoading = ref(false)
const assignSelected = ref(null)
const assignSelectedSite = ref(null)
const allSites = ref([])
const pickingCoords = ref(false)
const pickedCoords = ref(null)
const pickedAddress = ref('')
const pickedAddressLoading = ref(false)
const assignSaving = ref(false)
let geocodeGen = 0

// Place search (streets, cities) goes through Nominatim. Debounce so a
// burst of keystrokes is one request; the server also paces to one call
// per second.
const PLACE_SEARCH_MS = 500
const placeQuery = ref('')
const placeHits = ref([])
const placeLoading = ref(false)
const placeOpen = ref(false)
const placeEmpty = ref(false)
const placeHighlight = ref(0)
let placeTimer = null
let placeAbort = null
let placeGen = 0
let suppressPlaceSearch = false
let placeMarker = null

// Raw API response, kept around unfiltered so toggling a role filter never
// needs to re-fetch - only rebuild() below, which re-derives the laid-out
// devices/edges/layers from these plus `activeRoles`.
const rawDevices = ref([])
const rawEdges = ref([])
const rawServiceLinks = ref([])
// Sites are plotted unconditionally, independent of the role filter - a
// site is a location, not a device, so it has no role to filter by.
const rawSites = ref([])
const activeRoles = ref(new Set())
const opticalOnly = ref(false)
// Capacity (CN/CI) arcs are off until the operator turns them on. They are
// a separate service layer and otherwise cover the cable and optical lines.
const showCapacity = ref(false)
// Street-level zoom draws every device. Farther out, devices that share a
// site collapse to one marker so a campus does not stack every hostname.
// Starts collapsed: the map opens at country scale, then fits the network
// still below the detail zoom.
const clusterSites = ref(true)

const availableRoles = computed(() =>
  [...new Set(rawDevices.value.map((d) => d.role || 'Unassigned'))].sort(),
)

let map = null
let overlay = null

// Hovering shouldn't pop up info instantly - only once the pointer has
// rested on the same device/cable for a bit. `pending` tracks whatever's
// currently under the pointer (updated on every move, even before the
// delay elapses, so the tooltip lands at the cursor's latest position
// rather than where it was when the hover started) while `hoverTimer` is
// the one in-flight "reveal" callback; a hover onto a *different* object
// cancels it and restarts the wait instead of letting a stale one fire.
const HOVER_DELAY_MS = 400
const EDGE_HOVER_DELAY_MS = 200
// Extra pixels around the pointer so thin connection arcs are hittable
// without drawing them that wide. Pair with the invisible hit ArcLayer.
const PICKING_RADIUS_PX = 10
const CONNECTION_HIT_WIDTH_PX = 16
let hoverTimer = null
let pending = null

function handleHover(kind, { object, x, y }) {
  if (!object) {
    if (hoverTimer) clearTimeout(hoverTimer)
    hoverTimer = null
    pending = null
    hoverInfo.value = null
    return
  }

  const isSameObject = pending?.kind === kind && pending.object === object
  pending = { kind, object, x, y }

  if (isSameObject) {
    if (hoverInfo.value) hoverInfo.value = pending
    return
  }

  if (hoverTimer) clearTimeout(hoverTimer)
  hoverInfo.value = null
  hoverTimer = setTimeout(
    () => {
      hoverInfo.value = pending
      hoverTimer = null
    },
    kind === 'edge' ? EDGE_HOVER_DELAY_MS : HOVER_DELAY_MS,
  )
}

function siteLabel(site) {
  if (!site || site === 'Default') return 'No site'
  return site
}

function hardwareLabel(d) {
  return [d?.manufacturer, d?.model_name].filter((s) => !!(s && String(s).trim())).join(' · ')
}

const hoverPos = computed(() => {
  if (!hoverInfo.value) return null
  const w = mapWrap.value?.clientWidth ?? 0
  const h = mapWrap.value?.clientHeight ?? 0
  const x = hoverInfo.value.x
  const y = hoverInfo.value.y
  const flipX = w > 0 && x > w * 0.62
  const flipY = h > 0 && y > h * 0.72
  return {
    left: `${flipX ? x - 12 : x + 12}px`,
    top: `${flipY ? y - 12 : y + 12}px`,
    transform: `translate(${flipX ? '-100%' : '0'}, ${flipY ? '-100%' : '0'})`,
  }
})

const STATUS_COLORS = {
  active: [34, 197, 94],
  offline: [239, 68, 68],
  failed: [239, 68, 68],
  decommissioning: [239, 68, 68],
  planned: [234, 179, 8],
  staged: [234, 179, 8],
}

// Dark-on-white pills for the Liberty basemap. Device status fills stay
// the same so the legend above the map matches the dots.
const OVERLAY_PALETTE = {
  other: [100, 116, 139],
  siteRing: [71, 85, 105, 220],
  arcWidth: 2,
  deviceStroke: [51, 65, 85],
  deviceStrokeWidth: 1.5,
  labelText: [30, 41, 59],
  labelBg: [255, 255, 255, 230],
  siteLabelText: [71, 85, 105],
  siteLabelBg: [255, 255, 255, 230],
  edgeLabelText: [71, 85, 105],
}

// Line colors follow the service riding the link. LF and LI share fiber,
// VL and VI share wavelength, CN and CI share capacity. A cable with no
// optical hop stays neutral; one used by both fiber and wavelength is mixed.
const LINK_COLORS = {
  cable: [100, 116, 139, 210],
  fiber: [217, 119, 6, 235],
  wavelength: [147, 51, 234, 235],
  capacity: [2, 132, 199, 235],
  mixed: [190, 18, 60, 235],
}

const LINK_LEGEND = [
  { kind: 'cable', label: 'Cable' },
  { kind: 'fiber', label: 'Fiber (LF/LI)' },
  { kind: 'wavelength', label: 'Wavelength (VL/VI)' },
  { kind: 'capacity', label: 'Capacity (CN/CI)' },
]

function linkColor(kind) {
  return LINK_COLORS[kind] ?? LINK_COLORS.cable
}

// A site-to-site bundle is one stroke. A few parallel cables stay the
// normal width; a large bundle reads a little heavier, capped so it does
// not turn into a bar.
function arcWidth(d, extra = 0) {
  const n = d?.linkCount || 1
  const base = OVERLAY_PALETTE.arcWidth + extra
  if (n <= 1) return base
  return Math.min(base + Math.log2(n), 6)
}

function linkSwatch(kind) {
  const [r, g, b] = linkColor(kind)
  return `rgb(${r} ${g} ${b})`
}

function kindLabel(kind) {
  switch (kind) {
    case 'fiber':
      return 'Fiber (LF/LI)'
    case 'wavelength':
      return 'Wavelength (VL/VI)'
    case 'capacity':
      return 'Capacity (CN/CI)'
    case 'mixed':
      return 'Fiber and wavelength'
    default:
      return 'Cable'
  }
}

function statusColor(status) {
  return STATUS_COLORS[(status ?? '').toLowerCase()] ?? OVERLAY_PALETTE.other
}

// Devices with no coordinates of their own inherit their site's (see
// models.Device.Latitude/Longitude), so every device at one site starts
// out on the exact same point. Fan same-point devices out around that
// point instead of leaving them stacked. The ring is sized from how many
// devices share that point (see siteRingRadiusPx): more devices, a larger
// circle, with the same gap between names. Zooming in does not grow it.
function layoutDevices(devices, zoom) {
  const groups = new Map()
  for (const d of devices) {
    const key = `${d.latitude.toFixed(4)},${d.longitude.toFixed(4)}`
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(d)
  }

  const out = []
  for (const group of groups.values()) {
    const n = group.length
    const radiusDeg = siteRingRadiusDeg(n, group[0].latitude, zoom)
    group.forEach((d, i) => {
      if (n === 1) {
        out.push({ ...d, mapLat: d.latitude, mapLng: d.longitude })
        return
      }
      const angle = (2 * Math.PI * i) / n
      const latRad = (d.latitude * Math.PI) / 180
      out.push({
        ...d,
        mapLat: d.latitude + radiusDeg * Math.sin(angle),
        mapLng: d.longitude + (radiusDeg * Math.cos(angle)) / Math.cos(latRad),
      })
    })
  }
  return out
}

function placeEdges(edges, byID) {
  return edges
    .map((e) => {
      const a = byID.get(e.device_a_id)
      const b = byID.get(e.device_b_id)
      return a && b
        ? {
            ...e,
            source: [a.mapLng, a.mapLat],
            target: [b.mapLng, b.mapLat],
            // Great-circle midpoint would need slerp to be strictly correct,
            // but every connection here spans a short enough distance that
            // the plain lng/lat average reads as "the middle of the line".
            midpoint: [(a.mapLng + b.mapLng) / 2, (a.mapLat + b.mapLat) / 2],
            deviceAName: a.name,
            deviceBName: b.name,
            deviceASite: a.site,
            deviceBSite: b.site,
          }
        : null
    })
    .filter((e) => e !== null)
}

// Several services between the same two devices share one screen line.
// Bow each successive one a little higher so the colors stay visible.
function bowServiceLinks(links) {
  const seen = new Map()
  return links.map((e) => {
    const key =
      e.device_a_id < e.device_b_id
        ? `${e.device_a_id}:${e.device_b_id}`
        : `${e.device_b_id}:${e.device_a_id}`
    const n = seen.get(key) ?? 0
    seen.set(key, n + 1)
    return { ...e, bow: 0.22 + n * 0.14 }
  })
}

function buildLayers(
  devices,
  edges,
  serviceLinks,
  sites,
  clusters = null,
  zoom = SITE_DETAIL_ZOOM,
) {
  const palette = OVERLAY_PALETTE
  const overview = clusters != null
  const byID = new Map(devices.map((d) => [d.id, d]))

  // Overview arcs are already positioned on site anchors. Detail arcs still
  // need each device's ring coordinate.
  const arcs = overview ? edges : placeEdges(edges, byID)
  const serviceArcs = bowServiceLinks(overview ? serviceLinks : placeEdges(serviceLinks, byID))
  const labeledArcs = [...arcs, ...serviceArcs].filter((e) => e.label)

  // The hollow site ring is the same circle the devices sit on. A fixed
  // 12px radius stayed a speck at every zoom and did not enclose them.
  const deviceCountAt = new Map()
  for (const d of devices) {
    if (d.latitude == null || d.longitude == null) continue
    const key = `${Number(d.latitude).toFixed(4)},${Number(d.longitude).toFixed(4)}`
    deviceCountAt.set(key, (deviceCountAt.get(key) ?? 0) + 1)
  }
  const siteRadiusPx = (d) => {
    const key = `${Number(d.latitude).toFixed(4)},${Number(d.longitude).toFixed(4)}`
    const ring = siteRingRadiusPx(deviceCountAt.get(key) ?? 0, zoom)
    return ring > 0 ? ring : 16
  }

  return [
    // Sites render as a hollow ring beneath everything else, so a site with
    // devices still shows its ring (drawn under their dots) and a site with
    // none is still visible - the network map otherwise has nowhere to
    // place a site with no device of its own (see TopologySiteDTO).
    new ScatterplotLayer({
      id: 'sites',
      data: sites,
      pickable: true,
      stroked: true,
      filled: false,
      radiusUnits: 'pixels',
      // Deck.gl strokes in meters by default. One meter is a hair at street
      // zoom and a band hundreds of pixels wide nine levels further in.
      lineWidthUnits: 'pixels',
      getPosition: (d) => [d.mapLng, d.mapLat],
      getLineColor: palette.siteRing,
      getLineWidth: 2,
      lineWidthMinPixels: 2,
      getRadius: siteRadiusPx,
      radiusMinPixels: 1,
      // A busy site is a wide circle. The old 400px cap stopped the ring
      // growing once a site had about 20 devices.
      radiusMaxPixels: 8192,
      onHover: (info) => handleHover('site', info),
    }),
    // Wide, nearly-invisible pick target: the painted arc is 1.5–2px, which
    // is too thin to rest a pointer on. The visual layer drawn on top is
    // not pickable so it doesn't steal hits from this one.
    // greatCircle stays off. Deck.gl rebuilds those endpoints in float32,
    // so the stroke drifts off the device dot as you zoom in (gone entirely
    // by the high teens). These links are short enough that a mercator line
    // still meets the same dots the scatter layer draws.
    new ArcLayer({
      id: 'connections-hit',
      data: arcs,
      pickable: true,
      getSourcePosition: (d) => d.source,
      getTargetPosition: (d) => d.target,
      getSourceColor: [0, 0, 0, 1],
      getTargetColor: [0, 0, 0, 1],
      getWidth: CONNECTION_HIT_WIDTH_PX,
      widthMinPixels: CONNECTION_HIT_WIDTH_PX,
      getHeight: 0,
      greatCircle: false,
      onHover: (info) => handleHover('edge', info),
    }),
    new ArcLayer({
      id: 'connections',
      data: arcs,
      pickable: false,
      getSourcePosition: (d) => d.source,
      getTargetPosition: (d) => d.target,
      getSourceColor: (d) => linkColor(d.kind),
      getTargetColor: (d) => linkColor(d.kind),
      getWidth: (d) => arcWidth(d),
      getHeight: 0,
      greatCircle: false,
    }),
    new ArcLayer({
      id: 'service-links-hit',
      data: serviceArcs,
      pickable: true,
      getSourcePosition: (d) => d.source,
      getTargetPosition: (d) => d.target,
      getSourceColor: [0, 0, 0, 1],
      getTargetColor: [0, 0, 0, 1],
      getWidth: CONNECTION_HIT_WIDTH_PX,
      widthMinPixels: CONNECTION_HIT_WIDTH_PX,
      getHeight: (d) => d.bow,
      greatCircle: false,
      onHover: (info) => handleHover('edge', info),
    }),
    new ArcLayer({
      id: 'service-links',
      data: serviceArcs,
      pickable: false,
      getSourcePosition: (d) => d.source,
      getTargetPosition: (d) => d.target,
      getSourceColor: (d) => linkColor(d.kind),
      getTargetColor: (d) => linkColor(d.kind),
      getWidth: (d) => arcWidth(d, 0.5),
      getHeight: (d) => d.bow,
      greatCircle: false,
    }),
    new ScatterplotLayer({
      id: 'devices',
      data: devices,
      pickable: true,
      stroked: true,
      radiusUnits: 'pixels',
      lineWidthUnits: 'pixels',
      getPosition: (d) => [d.mapLng, d.mapLat],
      getFillColor: (d) => statusColor(d.status),
      getLineColor: palette.deviceStroke,
      lineWidthMinPixels: palette.deviceStrokeWidth,
      getRadius: (d) => (highlightedDeviceId() === d.id ? 9 : 6),
      radiusMinPixels: 5,
      radiusMaxPixels: 12,
      getLineWidth: (d) => (highlightedDeviceId() === d.id ? 2.5 : palette.deviceStrokeWidth),
      onClick: ({ object }) => {
        selected.value = object ?? null
        if (assignMode.value && object) {
          const full = allDevices.value.find((d) => d.id === object.id) ?? object
          selectAssignDevice(full, { fromMap: true })
        }
      },
      onHover: (info) => handleHover('device', info),
    }),
    ...(clusters?.length
      ? [
          new ScatterplotLayer({
            id: 'site-clusters',
            data: clusters,
            pickable: true,
            stroked: true,
            radiusUnits: 'pixels',
            lineWidthUnits: 'pixels',
            getPosition: (d) => [d.mapLng, d.mapLat],
            getFillColor: (d) => statusColor(d.status),
            getLineColor: palette.deviceStroke,
            getLineWidth: palette.deviceStrokeWidth,
            lineWidthMinPixels: palette.deviceStrokeWidth,
            getRadius: 9,
            radiusMinPixels: 8,
            radiusMaxPixels: 14,
            onClick: ({ object }) => {
              if (!object || pickingCoords.value) return
              openCluster(object)
            },
            onHover: (info) => handleHover('cluster', info),
          }),
        ]
      : []),
    new TextLayer({
      id: 'site-labels',
      data: sites,
      getPosition: (d) => [d.mapLng, d.mapLat],
      getText: (d) => d.name,
      getColor: palette.siteLabelText,
      getSize: 11,
      getPixelOffset: [0, -16],
      background: true,
      getBackgroundColor: palette.siteLabelBg,
      backgroundPadding: [4, 2],
      fontFamily: '"Helvetica Neue", Arial, sans-serif',
    }),
    new TextLayer({
      id: 'edge-labels',
      data: labeledArcs,
      pickable: true,
      getPosition: (d) => d.midpoint,
      getText: (d) => d.label,
      getColor: (d) => (d.kind ? linkColor(d.kind) : palette.edgeLabelText),
      getSize: 11,
      background: true,
      getBackgroundColor: palette.labelBg,
      backgroundPadding: [4, 2],
      fontFamily: '"Helvetica Neue", Arial, sans-serif',
      onHover: (info) => handleHover('edge', info),
    }),
    new TextLayer({
      id: 'device-labels',
      data: devices,
      getPosition: (d) => [d.mapLng, d.mapLat],
      getText: (d) => d.name,
      getColor: palette.labelText,
      getSize: 12,
      getPixelOffset: [0, 14],
      background: true,
      getBackgroundColor: palette.labelBg,
      backgroundPadding: [4, 2],
      fontFamily: '"Helvetica Neue", Arial, sans-serif',
    }),
    ...(clusters?.length
      ? [
          new TextLayer({
            id: 'cluster-labels',
            data: clusters,
            pickable: true,
            getPosition: (d) => [d.mapLng, d.mapLat],
            getText: (d) => d.name,
            getColor: palette.labelText,
            getSize: 13,
            getPixelOffset: [0, -18],
            background: true,
            getBackgroundColor: palette.labelBg,
            backgroundPadding: [4, 2],
            fontFamily: '"Helvetica Neue", Arial, sans-serif',
            onClick: ({ object }) => {
              if (!object || pickingCoords.value) return
              openCluster(object)
            },
            onHover: (info) => handleHover('cluster', info),
          }),
        ]
      : []),
    ...(pickedCoords.value
      ? [
          new ScatterplotLayer({
            id: 'pick-pin',
            data: [pickedCoords.value],
            pickable: false,
            stroked: true,
            filled: true,
            radiusUnits: 'pixels',
            lineWidthUnits: 'pixels',
            getPosition: (d) => [d.lng, d.lat],
            getFillColor: [249, 115, 22],
            getLineColor: [154, 52, 18],
            getLineWidth: 1.5,
            lineWidthMinPixels: 1.5,
            getRadius: 8,
            radiusMinPixels: 7,
            radiusMaxPixels: 12,
          }),
        ]
      : []),
  ]
}

function highlightedDeviceId() {
  return assignSelected.value?.id ?? selected.value?.id ?? null
}

// Sites have their own already-resolved coordinates (no fan-out needed the
// way same-point devices get, see layoutDevices) - just give them the same
// mapLat/mapLng shape buildLayers/fitToPoints expect from a device.
function layoutSites(sites) {
  return sites.map((s) => ({ ...s, mapLat: s.latitude, mapLng: s.longitude }))
}

// Fits the map to every device and site currently on it, so a site with no
// devices of its own is still within the initial view rather than only
// ones a device happens to be plotted at.
function fitToPoints(devices, sites) {
  const points = [...devices, ...sites]
  if (!points.length) return
  let minLat = Infinity
  let maxLat = -Infinity
  let minLng = Infinity
  let maxLng = -Infinity
  for (const p of points) {
    minLat = Math.min(minLat, p.mapLat)
    maxLat = Math.max(maxLat, p.mapLat)
    minLng = Math.min(minLng, p.mapLng)
    maxLng = Math.max(maxLng, p.mapLng)
  }
  map.fitBounds(
    [
      [minLng, minLat],
      [maxLng, maxLat],
    ],
    { padding: 60, duration: 0, maxZoom: 12 },
  )
}

// Re-derives the map from `rawDevices`/`rawEdges`/`rawSites` filtered down
// to `activeRoles` (sites are unaffected by the role filter - see
// `rawSites`). Devices hidden by the filter are dropped before
// layoutDevices runs, not after - so a site's fan-out radius (driven by how
// many devices land on the same point, see layoutDevices) shrinks to match
// what's actually visible instead of the site's full device count.
function rebuild() {
  const devices = rawDevices.value.filter((d) => {
    if (d.latitude == null || d.longitude == null) return false
    if (!activeRoles.value.has(d.role || 'Unassigned')) return false
    if (opticalOnly.value && !d.optical_kind) return false
    return true
  })
  const laidOutSites = layoutSites(
    rawSites.value.filter((s) => s.latitude != null && s.longitude != null),
  )
  const serviceLinks = showCapacity.value
    ? rawServiceLinks.value
    : rawServiceLinks.value.filter((l) => l.kind !== 'capacity')
  // Fit still uses every device, including ones folded into a site marker,
  // so the opening view covers the network rather than only the site pins.
  const zoom = map?.getZoom?.()
  const laidOutDevices = layoutDevices(devices, zoom)
  let layers
  if (clusterSites.value) {
    const overview = aggregateBySite({
      devices,
      sites: laidOutSites,
      edges: rawEdges.value,
      serviceLinks,
    })
    const individuals = layoutDevices(overview.individuals, zoom)
    layers = buildLayers(
      individuals,
      applyLaidOutEndpoints(overview.arcs, individuals),
      applyLaidOutEndpoints(overview.serviceArcs, individuals),
      overview.bareSites,
      overview.clusters,
      zoom,
    )
  } else {
    layers = buildLayers(laidOutDevices, rawEdges.value, serviceLinks, laidOutSites, null, zoom)
  }
  overlay?.setProps({ layers })
  return { devices: laidOutDevices, sites: laidOutSites }
}

// Click a site marker to frame its devices and cross into the per-device
// drawing. A site whose devices cover more than the detail zoom can show
// at once is pushed to that zoom, centered on the same frame.
function openCluster(cluster) {
  if (!map || !cluster) return
  const pts = (cluster.devices ?? []).filter((d) => d.latitude != null && d.longitude != null)
  if (!pts.length) {
    map.flyTo({
      center: [cluster.mapLng, cluster.mapLat],
      zoom: SITE_OPEN_ZOOM,
      duration: 650,
    })
    return
  }
  let minLat = Infinity
  let maxLat = -Infinity
  let minLng = Infinity
  let maxLng = -Infinity
  for (const d of pts) {
    minLat = Math.min(minLat, d.latitude)
    maxLat = Math.max(maxLat, d.latitude)
    minLng = Math.min(minLng, d.longitude)
    maxLng = Math.max(maxLng, d.longitude)
  }
  const pad = 0.0008
  map.fitBounds(
    [
      [minLng - pad, minLat - pad],
      [maxLng + pad, maxLat + pad],
    ],
    { padding: 72, duration: 650, maxZoom: 16 },
  )
  map.once('moveend', () => {
    if (!map || !clusterSites.value) return
    map.easeTo({ zoom: SITE_OPEN_ZOOM, duration: 350 })
  })
}

function onMapZoom() {
  if (!map) return
  const next = clusterModeForZoom(clusterSites.value, map.getZoom())
  const modeChanged = next !== clusterSites.value
  if (modeChanged) clusterSites.value = next
  // The ring is a fixed screen size, so its ground radius has to be laid
  // out again while the gesture is still moving. An overview that stays
  // clustered has no ring to resize.
  if (modeChanged || !clusterSites.value) rebuild()
}

function toggleRole(role) {
  if (activeRoles.value.has(role)) {
    activeRoles.value.delete(role)
  } else {
    activeRoles.value.add(role)
  }
  rebuild()
}

function showAllRoles() {
  activeRoles.value = new Set(availableRoles.value)
  rebuild()
}

function toggleOpticalOnly() {
  opticalOnly.value = !opticalOnly.value
  rebuild()
}

function toggleCapacity() {
  showCapacity.value = !showCapacity.value
  rebuild()
}

function saveDefaultRoles() {
  try {
    localStorage.setItem(DEFAULT_ROLES_STORAGE_KEY, JSON.stringify([...activeRoles.value]))
    toast.add({
      color: 'success',
      title: 'Saved',
      description: 'Role filter saved as default.',
      duration: 3000,
    })
  } catch {
    toast.add({
      color: 'error',
      title: 'Error',
      description: "Couldn't save the role filter - browser storage is unavailable.",
      duration: 3000,
    })
  }
}

function loadTopology() {
  loading.value = true
  error.value = null
  getTopology()
    .then((data) => {
      rawDevices.value = data.devices ?? []
      rawEdges.value = data.edges ?? []
      rawServiceLinks.value = data.service_links ?? []
      rawSites.value = data.sites ?? []
      // A saved default only applies to roles that still exist - a role
      // dropped from Netbox since the save shouldn't silently hide devices
      // that no longer have any way to be un-filtered from the UI.
      const savedRoles = readDefaultRoles()?.filter((r) => availableRoles.value.includes(r))
      activeRoles.value = new Set(savedRoles?.length ? savedRoles : availableRoles.value)
      const { devices, sites } = rebuild()
      fitToPoints(devices, sites)
    })
    .catch(() => {
      error.value = 'Failed to load network topology.'
    })
    .finally(() => {
      loading.value = false
    })
}

function applyAllDevices(data) {
  allDevices.value = data.devices ?? []
  allSites.value = data.sites ?? []
  if (assignSelected.value) {
    assignSelected.value =
      allDevices.value.find((d) => d.id === assignSelected.value.id) ?? assignSelected.value
  }
  if (assignSelectedSite.value) {
    assignSelectedSite.value =
      allSites.value.find((s) => s.id === assignSelectedSite.value.id) ?? assignSelectedSite.value
  }
}

function loadAllDevices() {
  allDevicesLoading.value = true
  return getTopologyDevices()
    .then((data) => {
      applyAllDevices(data)
    })
    .catch(() => {
      toast.add({
        color: 'error',
        title: 'Error',
        description: 'Failed to load devices for site assignment.',
        duration: 4000,
      })
    })
    .finally(() => {
      allDevicesLoading.value = false
    })
}

function panTo(lat, lng, minZoom = 10) {
  if (!map || lat == null || lng == null) return
  map.flyTo({
    center: [lng, lat],
    zoom: Math.max(map.getZoom(), minZoom),
    duration: 800,
  })
}

function setPicking(on) {
  pickingCoords.value = on
  if (map) {
    map.getCanvas().style.cursor = on ? 'crosshair' : ''
  }
}

function hasMappableCoords(d) {
  return d?.latitude != null && d?.longitude != null
}

function clearPickedAddress() {
  geocodeGen += 1
  pickedAddress.value = ''
  pickedAddressLoading.value = false
}

function mapViewbox() {
  if (!map) return ''
  try {
    const b = map.getBounds()
    return [b.getWest(), b.getNorth(), b.getEast(), b.getSouth()].map((n) => n.toFixed(5)).join(',')
  } catch {
    return ''
  }
}

function clearPlaceMarker() {
  placeMarker?.remove()
  placeMarker = null
}

function showPlaceMarker(lng, lat) {
  if (!map || !Number.isFinite(lng) || !Number.isFinite(lat)) return
  clearPlaceMarker()
  placeMarker = new Marker({ color: '#0369a1' }).setLngLat([lng, lat]).addTo(map)
}

function placeSubtitle(hit) {
  const label = hit?.label || ''
  const name = hit?.name || ''
  if (name && label.toLowerCase().startsWith(name.toLowerCase())) {
    return label.slice(name.length).replace(/^,\s*/, '')
  }
  return label === name ? '' : label
}

function runPlaceSearch() {
  const q = placeQuery.value.trim()
  if (placeAbort) placeAbort.abort()
  placeAbort = null
  if ([...q].length < 2) {
    placeHits.value = []
    placeEmpty.value = false
    placeLoading.value = false
    placeOpen.value = false
    return
  }
  const gen = ++placeGen
  const ac = new AbortController()
  placeAbort = ac
  placeHits.value = []
  placeOpen.value = false
  placeLoading.value = true
  searchPlaces(q, mapViewbox(), { signal: ac.signal })
    .then((data) => {
      if (gen !== placeGen) return
      placeHits.value = Array.isArray(data) ? data : []
      placeHighlight.value = 0
      placeEmpty.value = placeHits.value.length === 0
      placeOpen.value = true
    })
    .catch((err) => {
      if (gen !== placeGen || err?.code === 'ERR_CANCELED') return
      placeHits.value = []
      placeEmpty.value = false
      placeOpen.value = false
      toast.add({
        color: 'error',
        title: 'Place search failed',
        description: err.response?.data?.error ?? err.message ?? 'Request failed.',
        duration: 4000,
      })
    })
    .finally(() => {
      if (gen === placeGen) placeLoading.value = false
    })
}

function schedulePlaceSearch() {
  if (placeTimer) clearTimeout(placeTimer)
  placeTimer = setTimeout(() => {
    placeTimer = null
    runPlaceSearch()
  }, PLACE_SEARCH_MS)
}

function pinPlaceQuery(next) {
  if (placeQuery.value === next) return
  suppressPlaceSearch = true
  placeQuery.value = next
}

function choosePlace(hit) {
  if (!hit || !map) return
  const [west, south, east, north] = hit.bbox ?? []
  const boxOk =
    [west, south, east, north].every((n) => Number.isFinite(n)) && east > west && north > south
  if (boxOk) {
    map.fitBounds(
      [
        [west, south],
        [east, north],
      ],
      { padding: 48, maxZoom: 17, duration: 700 },
    )
  } else if (Number.isFinite(hit.lng) && Number.isFinite(hit.lat)) {
    map.flyTo({ center: [hit.lng, hit.lat], zoom: 16, duration: 700 })
  }
  showPlaceMarker(hit.lng, hit.lat)
  if (placeTimer) clearTimeout(placeTimer)
  placeTimer = null
  if (placeAbort) placeAbort.abort()
  placeGen += 1
  pinPlaceQuery(hit.name || hit.label || '')
  placeHits.value = []
  placeEmpty.value = false
  placeOpen.value = false
  placeLoading.value = false
}

function onPlaceEnter() {
  if (!placeOpen.value) {
    if (placeTimer) clearTimeout(placeTimer)
    placeTimer = null
    runPlaceSearch()
    return
  }
  const hit = placeHits.value[placeHighlight.value] ?? placeHits.value[0]
  if (hit) choosePlace(hit)
}

function onPlaceEscape() {
  if (placeOpen.value) {
    placeOpen.value = false
    return
  }
  clearPlaceSearch()
}

function clearPlaceSearch() {
  if (placeTimer) clearTimeout(placeTimer)
  placeTimer = null
  if (placeAbort) placeAbort.abort()
  placeGen += 1
  pinPlaceQuery('')
  placeHits.value = []
  placeEmpty.value = false
  placeOpen.value = false
  placeLoading.value = false
  clearPlaceMarker()
}

function movePlaceHighlight(delta) {
  if (!placeHits.value.length) return
  placeOpen.value = true
  const n = placeHits.value.length
  placeHighlight.value = (placeHighlight.value + delta + n) % n
}

function onPlaceFocus() {
  if (placeHits.value.length || placeEmpty.value) placeOpen.value = true
}

function onPlaceFocusOut(event) {
  if (event.currentTarget.contains(event.relatedTarget)) return
  placeOpen.value = false
}

function lookupPickedAddress(lat, lng) {
  const gen = ++geocodeGen
  pickedAddress.value = ''
  pickedAddressLoading.value = true
  reverseGeocode(lat, lng)
    .then((data) => {
      if (gen !== geocodeGen) return
      pickedAddress.value = data?.address ?? ''
    })
    .catch(() => {
      if (gen !== geocodeGen) return
      pickedAddress.value = ''
    })
    .finally(() => {
      if (gen === geocodeGen) pickedAddressLoading.value = false
    })
}

function selectAssignDevice(device, { fromMap = false } = {}) {
  assignSelected.value = device
  assignSelectedSite.value = null
  selected.value = fromMap ? selected.value : null
  clearPickedAddress()
  pickedCoords.value = hasMappableCoords(device)
    ? { lat: device.latitude, lng: device.longitude }
    : null
  if (hasMappableCoords(device)) {
    panTo(device.latitude, device.longitude, SITE_OPEN_ZOOM)
    setPicking(false)
  } else {
    setPicking(authStore.canWrite)
  }
  rebuild()
}

function selectAssignSite(site) {
  assignSelectedSite.value = site
  assignSelected.value = null
  selected.value = null
  clearPickedAddress()
  pickedCoords.value = hasMappableCoords(site) ? { lat: site.latitude, lng: site.longitude } : null
  if (hasMappableCoords(site)) {
    panTo(site.latitude, site.longitude)
    setPicking(false)
  } else {
    setPicking(authStore.canWrite)
  }
  rebuild()
}

function toggleAssignMode() {
  assignMode.value = !assignMode.value
  if (assignMode.value) {
    loadAllDevices()
  } else {
    setPicking(false)
    pickedCoords.value = null
    clearPickedAddress()
    assignSelected.value = null
    assignSelectedSite.value = null
    rebuild()
  }
  nextTick(() => map?.resize())
}

function onUseSite(site) {
  clearPickedAddress()
  pickedCoords.value = { lat: site.latitude, lng: site.longitude }
  setPicking(false)
  panTo(site.latitude, site.longitude)
  rebuild()
}

function sameSite(d, siteName, siteId) {
  if (siteId && d.site_id && d.site_id === siteId) return true
  if (siteName && d.site === siteName) return true
  return false
}

function coordsMatch(d, lat, lng) {
  return d.latitude === lat && d.longitude === lng
}

// Map layers read TopologyDeviceDTO (plain lat/lng). The assign panel uses
// the list DTO, where GPS is optional — copy the assigned numbers onto the
// shape rebuild()/layoutDevices expect.
function deviceOnMap(d, latitude, longitude) {
  return {
    id: d.id,
    name: d.name,
    site: d.site,
    role: d.role || 'Unassigned',
    status: d.status,
    manufacturer: d.manufacturer,
    model_name: d.model_name,
    optical_kind: d.optical_kind ?? '',
    latitude: Number(latitude),
    longitude: Number(longitude),
  }
}

function revealRole(role) {
  const r = role || 'Unassigned'
  if (activeRoles.value.has(r)) return
  activeRoles.value = new Set([...activeRoles.value, r])
}

// Insert or move devices on the map immediately after an assign. A device
// that had no GPS is missing from rawDevices (the topology payload omits
// it), so mapping over the existing array would never add it.
function placeDevicesOnMap(devices, latitude, longitude) {
  if (latitude == null || longitude == null || !devices.length) return
  const byId = new Map(rawDevices.value.map((d) => [d.id, d]))
  for (const d of devices) {
    const next = deviceOnMap(d, latitude, longitude)
    byId.set(next.id, { ...byId.get(next.id), ...next })
    revealRole(next.role)
  }
  rawDevices.value = [...byId.values()]
}

function showAssignedOnMap(latitude, longitude) {
  pickedCoords.value = null
  setPicking(false)
  rebuild()
  panTo(latitude, longitude, SITE_OPEN_ZOOM)
}

// AssignLocation only returns the pinned device. Other devices at that
// site inherit the site's GPS (see netbox.AssignDeviceLocation), so
// refresh them in the assign panel and on the map instead of leaving
// them stacked on the old point. Devices with their own distinct GPS
// are left alone — same rule as the server.
function refreshDevicesAtSite(assigned, site, latitude, longitude) {
  if (assigned) {
    assignSelected.value = { ...assigned, latitude, longitude }
  }
  // No site in the response means GPS was written on this device only —
  // leave every other device (including ones that share its current
  // site) where they are.
  if (!site) {
    if (!assigned) return
    allDevices.value = allDevices.value.map((d) =>
      d.id === assigned.id ? { ...d, ...assigned, latitude, longitude } : d,
    )
    placeDevicesOnMap([{ ...assigned, latitude, longitude }], latitude, longitude)
    return
  }

  const siteName = site.name
  const siteId = assigned?.site_id ?? site.id

  const prev = rawSites.value.find(
    (s) => (site?.id != null && s.id === site.id) || (siteName && s.name === siteName),
  )
  const inheritsSite = (d) => {
    if (d.latitude == null && d.longitude == null) return true
    return !!(prev && coordsMatch(d, prev.latitude, prev.longitude))
  }

  const moved = []
  allDevices.value = allDevices.value.map((d) => {
    if (assigned && d.id === assigned.id) {
      const next = {
        ...d,
        ...assigned,
        site: siteName || d.site,
        site_id: siteId || d.site_id,
        latitude,
        longitude,
      }
      moved.push(next)
      return next
    }
    if (!sameSite(d, siteName, siteId) || !inheritsSite(d)) return d
    const next = {
      ...d,
      site: siteName || d.site,
      site_id: siteId || d.site_id,
      latitude,
      longitude,
    }
    moved.push(next)
    return next
  })
  if (assigned && !moved.some((d) => d.id === assigned.id)) {
    moved.push({ ...assigned, site: siteName, site_id: siteId, latitude, longitude })
  }
  placeDevicesOnMap(moved, latitude, longitude)
}

function onAssign({ site_name, latitude, longitude, physical_address }) {
  const device = assignSelected.value
  if (!device) return
  assignSaving.value = true
  const body = { latitude, longitude }
  if (site_name) body.site_name = site_name
  if (physical_address) body.physical_address = physical_address
  assignDeviceLocation(device.id, body)
    .then((data) => {
      const viaNetbox = !!device.netbox_id
      toast.add({
        color: 'success',
        title: 'Assigned',
        description: site_name
          ? `${device.name} → ${data.site?.name ?? site_name}${viaNetbox ? ' in NetBox' : ''}.`
          : `Coordinates saved on ${device.name}${viaNetbox ? ' in NetBox' : ''}.`,
        duration: 4000,
      })
      refreshDevicesAtSite(data.device ?? device, data.site, latitude, longitude)
      upsertRawSite(data.site)
      showAssignedOnMap(latitude, longitude)
      return reloadAfterAssign(latitude, longitude)
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Could not save location',
        description: err.response?.data?.error ?? err.message ?? 'Request failed.',
        duration: 5000,
      })
    })
    .finally(() => {
      assignSaving.value = false
    })
}

function upsertRawSite(site) {
  if (!site?.id) return
  const rest = rawSites.value.filter((s) => s.id !== site.id && s.name !== site.name)
  rawSites.value = [...rest, site]
}

function reloadAfterAssign(latitude, longitude) {
  return Promise.all([
    getTopology().then((topo) => {
      rawDevices.value = topo.devices ?? []
      rawEdges.value = topo.edges ?? []
      rawServiceLinks.value = topo.service_links ?? []
      rawSites.value = topo.sites ?? []
      rebuild()
      panTo(latitude, longitude)
    }),
    getTopologyDevices().then((list) => {
      applyAllDevices(list)
    }),
  ])
}

function onAssignSite({ latitude, longitude, via_device_id, physical_address }) {
  const site = assignSelectedSite.value
  if (!site) return
  if (via_device_id) {
    const device = allDevices.value.find((d) => d.id === Number(via_device_id))
    if (!device) return
    assignSaving.value = true
    const body = { latitude, longitude, site_name: site.name }
    if (physical_address) body.physical_address = physical_address
    assignDeviceLocation(device.id, body)
      .then((data) => {
        toast.add({
          color: 'success',
          title: 'Assigned',
          description: `${data.site?.name ?? site.name} updated in NetBox via ${device.name}.`,
          duration: 4000,
        })
        refreshDevicesAtSite(data.device ?? device, data.site ?? site, latitude, longitude)
        upsertRawSite(data.site)
        if (data.site) {
          assignSelectedSite.value = {
            ...site,
            ...data.site,
            latitude: data.site.latitude,
            longitude: data.site.longitude,
          }
        }
        showAssignedOnMap(latitude, longitude)
        return reloadAfterAssign(latitude, longitude)
      })
      .catch((err) => {
        toast.add({
          color: 'error',
          title: 'Could not save location',
          description: err.response?.data?.error ?? err.message ?? 'Request failed.',
          duration: 5000,
        })
      })
      .finally(() => {
        assignSaving.value = false
      })
    return
  }
  assignSaving.value = true
  assignSiteLocation(site.id, { latitude, longitude })
    .then((data) => {
      toast.add({
        color: 'success',
        title: 'Assigned',
        description: `Coordinates saved on ${data.site?.name ?? site.name}.`,
        duration: 4000,
      })
      upsertRawSite(data.site)
      if (data.site) {
        assignSelectedSite.value = {
          ...site,
          ...data.site,
          latitude: data.site.latitude,
          longitude: data.site.longitude,
        }
      }
      refreshDevicesAtSite(null, data.site ?? site, latitude, longitude)
      showAssignedOnMap(latitude, longitude)
      return reloadAfterAssign(latitude, longitude)
    })
    .catch((err) => {
      toast.add({
        color: 'error',
        title: 'Could not save location',
        description: err.response?.data?.error ?? err.message ?? 'Request failed.',
        duration: 5000,
      })
    })
    .finally(() => {
      assignSaving.value = false
    })
}

watch([assignSelected, assignSelectedSite, pickedCoords], () => {
  if (overlay) rebuild()
})

watch(placeQuery, () => {
  if (suppressPlaceSearch) {
    suppressPlaceSearch = false
    return
  }
  clearPlaceMarker()
  placeEmpty.value = false
  if ([...placeQuery.value.trim()].length < 2) {
    if (placeTimer) clearTimeout(placeTimer)
    placeTimer = null
    if (placeAbort) placeAbort.abort()
    placeGen += 1
    placeHits.value = []
    placeOpen.value = false
    placeLoading.value = false
    return
  }
  schedulePlaceSearch()
})

function resizeMap() {
  // Fullscreen changes the stage size without a layout pass MapLibre
  // always notices. Measure again once the box has its new height.
  nextTick(() => map?.resize())
}

onMounted(() => {
  document.addEventListener('fullscreenchange', resizeMap)
  map = new MaplibreMap({
    container: mapContainer.value,
    style: BASEMAP_STYLE,
    center: [15, 58],
    zoom: 3,
    pitch: 0,
    antialias: true,
  })
  map.addControl(new NavigationControl({ visualizePitch: true }), 'top-right')
  // Fullscreen the stage, not the canvas: the device card and hover
  // tooltip are siblings of the canvas and would otherwise stay behind.
  map.addControl(new FullscreenControl({ container: mapWrap.value }), 'top-right')

  overlay = new MapboxOverlay({ layers: [], pickingRadius: PICKING_RADIUS_PX })
  map.addControl(overlay)

  map.on('click', (e) => {
    if (!pickingCoords.value) return
    // NetBox GPS fields are xx.yyyyyy (6 decimal places); a raw map click
    // has more digits and NetBox rejects the site POST with 400.
    const lat = Number(e.lngLat.lat.toFixed(6))
    const lng = Number(e.lngLat.lng.toFixed(6))
    pickedCoords.value = { lat, lng }
    lookupPickedAddress(lat, lng)
    rebuild()
  })

  map.on('zoom', onMapZoom)
  map.on('load', loadTopology)
})

onBeforeUnmount(() => {
  document.removeEventListener('fullscreenchange', resizeMap)
  if (placeTimer) clearTimeout(placeTimer)
  if (placeAbort) placeAbort.abort()
  clearPlaceMarker()
  if (document.fullscreenElement === mapWrap.value) document.exitFullscreen()
  map?.remove()
  map = null
  overlay = null
})
</script>

<template>
  <div class="card flex min-h-0 flex-1 flex-col overflow-hidden">
    <div class="flex flex-wrap gap-2 items-center justify-between mb-4 shrink-0">
      <div class="flex flex-wrap items-center gap-4">
        <h4 class="m-0">Network map</h4>
        <UButton
          label="Assign locations"
          size="xs"
          color="primary"
          icon="i-lucide-map-pin"
          :variant="assignMode ? 'solid' : 'outline'"
          @click="toggleAssignMode"
        />
      </div>
      <div class="flex items-center gap-3 text-sm text-muted-color">
        <span class="flex items-center gap-1">
          <span class="size-2.5 rounded-full" style="background: rgb(34 197 94)" />Active
        </span>
        <span class="flex items-center gap-1">
          <span class="size-2.5 rounded-full" style="background: rgb(239 68 68)" />Offline/failed
        </span>
        <span class="flex items-center gap-1">
          <span class="size-2.5 rounded-full" style="background: rgb(234 179 8)" />Planned/staged
        </span>
        <span class="flex items-center gap-1">
          <span class="size-2.5 rounded-full" style="background: rgb(100 116 139)" />Other
        </span>
        <span class="mx-1 h-3 w-px bg-default" />
        <span v-for="item in LINK_LEGEND" :key="item.kind" class="flex items-center gap-1">
          <span
            class="inline-block h-0.5 w-4 rounded-full"
            :style="{ background: linkSwatch(item.kind) }"
          />
          {{ item.label }}
        </span>
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" :title="error" class="mb-4 shrink-0" />

    <div class="flex flex-wrap gap-2 items-center mb-4 shrink-0">
      <UButton
        v-if="availableRoles.length"
        label="All"
        size="xs"
        color="primary"
        :variant="activeRoles.size === availableRoles.length ? 'solid' : 'outline'"
        @click="showAllRoles"
      />
      <UButton
        v-if="availableRoles.length"
        label="Optical only"
        size="xs"
        color="primary"
        :variant="opticalOnly ? 'solid' : 'outline'"
        @click="toggleOpticalOnly"
      />
      <UButton
        v-if="availableRoles.length"
        label="Capacity (CN/CI)"
        size="xs"
        color="primary"
        :variant="showCapacity ? 'solid' : 'outline'"
        @click="toggleCapacity"
      />
      <UButton
        v-for="role in availableRoles"
        :key="role"
        :label="role"
        size="xs"
        color="primary"
        :variant="activeRoles.has(role) ? 'solid' : 'outline'"
        @click="toggleRole(role)"
      />
      <UButton
        v-if="availableRoles.length"
        label="Save as default"
        icon="i-lucide-save"
        size="xs"
        color="neutral"
        variant="ghost"
        class="ml-auto"
        @click="saveDefaultRoles"
      />
    </div>

    <div class="flex min-h-0 flex-1 gap-3 overflow-hidden">
      <SiteAssignPanel
        v-if="assignMode"
        :devices="allDevices"
        :sites="allSites.length ? allSites : rawSites"
        :selected-id="assignSelected?.id ?? null"
        :selected-site-id="assignSelectedSite?.id ?? null"
        :can-write="authStore.canWrite"
        :picking="pickingCoords"
        :picked="pickedCoords"
        :address="pickedAddress"
        :address-loading="pickedAddressLoading"
        :saving="assignSaving"
        :loading="allDevicesLoading"
        @select="selectAssignDevice"
        @select-site="selectAssignSite"
        @update:picking="setPicking"
        @use-site="onUseSite"
        @assign="onAssign"
        @assign-site="onAssignSite"
      />
      <div
        ref="mapWrap"
        class="map-stage relative min-h-0 flex-1 rounded-lg overflow-hidden border border-default"
        :class="pickingCoords ? 'cursor-crosshair ring-2 ring-primary' : ''"
      >
        <!--
        w-full h-full, not absolute inset-0: maplibre-gl.css sets
        `.maplibregl-map { position: relative }` on this exact element
        (the class it adds to the container it's given), which wins the
        cascade over Tailwind's `.absolute` here since maplibre's
        stylesheet loads after Tailwind's - collapsing it to 0 height
        (top/bottom:0 on a `position:relative` box doesn't size it the way
        it would under `absolute`). Percentage sizing off the parent's
        explicit height sidesteps the conflict instead of fighting it.
      -->
        <div ref="mapContainer" class="w-full h-full" />

        <div v-if="loading" class="absolute inset-0 flex items-center justify-center bg-default/60">
          <UIcon name="i-lucide-loader-2" class="size-8 animate-spin" />
        </div>

        <div class="absolute top-3 left-3 z-30 flex w-80 max-w-[calc(100%-4.5rem)] flex-col gap-2">
          <div class="relative" @focusout="onPlaceFocusOut">
            <UInput
              v-model="placeQuery"
              icon="i-lucide-search"
              size="sm"
              placeholder="Search streets, cities…"
              aria-label="Search streets, cities"
              :loading="placeLoading"
              :ui="{ trailing: 'pe-1' }"
              role="combobox"
              aria-autocomplete="list"
              aria-controls="place-search-list"
              :aria-expanded="placeOpen"
              @keydown.enter.prevent="onPlaceEnter"
              @keydown.esc="onPlaceEscape"
              @keydown.down.prevent="movePlaceHighlight(1)"
              @keydown.up.prevent="movePlaceHighlight(-1)"
              @focus="onPlaceFocus"
            >
              <template v-if="placeQuery && !placeLoading" #trailing>
                <UButton
                  color="neutral"
                  variant="link"
                  size="sm"
                  icon="i-lucide-x"
                  aria-label="Clear search"
                  title="Clear search"
                  @mousedown.prevent
                  @click="clearPlaceSearch"
                />
              </template>
            </UInput>
            <ul
              v-if="placeOpen && placeHits.length"
              id="place-search-list"
              role="listbox"
              class="absolute left-0 right-0 top-full z-10 mt-1 max-h-72 overflow-auto rounded-lg border border-default bg-default py-1 text-sm shadow-lg"
            >
              <li
                v-for="(hit, i) in placeHits"
                :key="`${hit.lat},${hit.lng},${hit.label}`"
                role="option"
                :aria-selected="i === placeHighlight"
                class="cursor-pointer px-3 py-1.5"
                :class="i === placeHighlight ? 'bg-primary/10' : ''"
                @mousedown.prevent="choosePlace(hit)"
                @mousemove="placeHighlight = i"
              >
                <div class="truncate font-medium">{{ hit.name }}</div>
                <div v-if="placeSubtitle(hit)" class="truncate text-xs text-muted-color">
                  {{ placeSubtitle(hit) }}
                </div>
              </li>
            </ul>
            <div
              v-else-if="placeOpen && placeEmpty"
              class="absolute left-0 right-0 top-full z-10 mt-1 rounded-lg border border-default bg-default px-3 py-2 text-sm text-muted-color shadow-lg"
            >
              No places found.
            </div>
          </div>

          <div
            v-if="pickingCoords"
            class="rounded-lg border border-default bg-default px-3 py-2 text-sm shadow-lg"
          >
            Click the map to set latitude and longitude.
          </div>

          <div
            v-if="selected && !assignMode"
            class="w-full rounded-lg border border-default bg-default p-3 shadow-lg"
          >
            <div class="flex items-start justify-between gap-2 mb-2">
              <div class="font-medium">{{ selected.name }}</div>
              <UButton
                icon="i-lucide-x"
                size="xs"
                color="neutral"
                variant="ghost"
                @click="selected = null"
              />
            </div>
            <div class="text-sm text-muted-color space-y-1">
              <div v-if="hardwareLabel(selected)">{{ hardwareLabel(selected) }}</div>
              <div>Site: {{ selected.site || '-' }}</div>
              <div>Role: {{ selected.role || '-' }}</div>
              <div>Status: {{ selected.status || '-' }}</div>
            </div>
          </div>
        </div>

        <div
          v-if="hoverInfo"
          class="absolute z-20 w-max max-w-80 rounded-md border border-default bg-default px-2.5 py-1.5 text-xs shadow-lg pointer-events-none"
          :style="hoverPos"
        >
          <template v-if="hoverInfo.kind === 'device'">
            <div class="font-medium">{{ hoverInfo.object.name }}</div>
            <div v-if="hardwareLabel(hoverInfo.object)" class="text-muted-color">
              {{ hardwareLabel(hoverInfo.object) }}
            </div>
            <div class="text-muted-color">
              {{ hoverInfo.object.site || '-' }} · {{ hoverInfo.object.role || '-' }} ·
              {{ hoverInfo.object.status || '-' }}
            </div>
          </template>
          <template v-else-if="hoverInfo.kind === 'site'">
            <div class="font-medium">{{ hoverInfo.object.name }}</div>
          </template>
          <template v-else-if="hoverInfo.kind === 'cluster'">
            <div class="font-medium">{{ hoverInfo.object.name }}</div>
            <div class="text-muted-color">
              {{ hoverInfo.object.deviceCount }}
              {{ hoverInfo.object.deviceCount === 1 ? 'device' : 'devices' }}
            </div>
            <div v-if="hoverInfo.object.statusText" class="text-muted-color">
              {{ hoverInfo.object.statusText }}
            </div>
          </template>
          <template v-else>
            <div class="space-y-1.5">
              <div>
                <div class="font-medium">{{ kindLabel(hoverInfo.object.kind) }}</div>
                <div v-if="hoverInfo.object.linkCount > 1" class="text-muted-color">
                  {{ hoverInfo.object.linkCount }} links
                </div>
                <div v-if="hoverInfo.object.service_id" class="text-muted-color">
                  {{ hoverInfo.object.service_id }}
                </div>
                <div v-else-if="hoverInfo.object.service_ids?.length" class="text-muted-color">
                  {{ hoverInfo.object.service_ids.join(', ') }}
                </div>
              </div>
              <div>
                <div class="text-[10px] font-semibold uppercase tracking-wide text-muted-color">
                  A
                </div>
                <div class="font-medium">{{ hoverInfo.object.deviceAName }}</div>
                <div class="text-muted-color">
                  {{ siteLabel(hoverInfo.object.deviceASite) }}
                  <template v-if="hoverInfo.object.interface_a">
                    · {{ hoverInfo.object.interface_a }}
                  </template>
                </div>
                <div
                  v-if="hoverInfo.object.interface_a_description"
                  class="text-muted-color whitespace-pre-wrap"
                >
                  {{ hoverInfo.object.interface_a_description }}
                </div>
              </div>
              <div>
                <div class="text-[10px] font-semibold uppercase tracking-wide text-muted-color">
                  B
                </div>
                <div class="font-medium">{{ hoverInfo.object.deviceBName }}</div>
                <div class="text-muted-color">
                  {{ siteLabel(hoverInfo.object.deviceBSite) }}
                  <template v-if="hoverInfo.object.interface_b">
                    · {{ hoverInfo.object.interface_b }}
                  </template>
                </div>
                <div
                  v-if="hoverInfo.object.interface_b_description"
                  class="text-muted-color whitespace-pre-wrap"
                >
                  {{ hoverInfo.object.interface_b_description }}
                </div>
              </div>
              <div v-if="hoverInfo.object.label" class="text-muted-color">
                {{ hoverInfo.object.label }}
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Fullscreen lifts the stage out of the page column. Drop the card chrome
   so the map fills the screen edge to edge. */
.map-stage:fullscreen {
  border-radius: 0;
  border-color: transparent;
}
</style>
