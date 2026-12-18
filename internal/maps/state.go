package maps

import (
	"context"
	"math"
	"net"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/internal/monitor"
	"github.com/abundo/factum2/internal/providers/catalog"
	"github.com/abundo/factum2/internal/providers/icingastatus"
	"github.com/abundo/factum2/internal/providers/librenmsstatus"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// Quality markers for live map samples. Stale is not down.
const (
	QualityFresh   = "fresh"
	QualityStale   = "stale"
	QualityMissing = "missing"
	QualityError   = "error"
)

// DefaultFreshFor is how recent a Prometheus sample must be to count as fresh.
const DefaultFreshFor = 3 * time.Minute

// LiveDeps are optional read clients used when building a map state snapshot.
// Nil clients are treated as unconfigured (missing/error as appropriate).
type LiveDeps struct {
	PromQL   *promql.Client
	Icinga   *icingastatus.Client
	LibreNMS *librenmsstatus.Client
	// Native is a PromQL-compatible client pointed at VictoriaMetrics.
	// Used when Settings.NativeMonitorEnabled is on; falls back to PromQL.
	Native *promql.Client
	// PreferNative forces native-first even when Settings flag is unset
	// (tests). Production path reads the Settings flag inside State.
	PreferNative bool
	// Now overrides time.Now in tests.
	Now func() time.Time
	// FreshFor overrides DefaultFreshFor.
	FreshFor time.Duration
	// RateWindow is the PromQL rate window (default 5m).
	RateWindow string
}

// StateSnapshot is the live overlay for a map. It is never persisted in the
// layout document.
type StateSnapshot struct {
	MapID       uint                     `json:"map_id"`
	Revision    int                      `json:"revision"`
	GeneratedAt time.Time                `json:"generated_at"`
	Nodes       map[string]NodeState     `json:"nodes"`
	Edges       map[string]EdgeState     `json:"edges"`
	Providers   map[string]ProviderHealth `json:"providers"`
}

// ProviderHealth summarizes whether a provider answered.
type ProviderHealth struct {
	OK       bool   `json:"ok"`
	Optional bool   `json:"optional,omitempty"`
	Error    string `json:"error,omitempty"`
	Skipped  bool   `json:"skipped,omitempty"`
}

// NodeState is live status for a map node.
type NodeState struct {
	Resource   *Resource      `json:"resource,omitempty"`
	Status     *StatusSample  `json:"status,omitempty"`
	LibrenmsID uint           `json:"librenms_id,omitempty"`
	LibreNMS   *StatusSample  `json:"librenms,omitempty"`
	// Native is active-check / SNMP check state from factum2-monitor (M4).
	// Independent of Icinga Status; stale ≠ down.
	Native *StatusSample `json:"native,omitempty"`
}

// EdgeState holds directional live metrics for a link.
type EdgeState struct {
	SourceToTarget *MetricSample `json:"sourceToTarget,omitempty"`
	TargetToSource *MetricSample `json:"targetToSource,omitempty"`
}

// MetricSample is one live metric observation.
type MetricSample struct {
	Value           *float64  `json:"value"`
	Unit            string    `json:"unit,omitempty"`
	UtilizationPct  *float64  `json:"utilization_pct,omitempty"`
	Quality         string    `json:"quality"`
	Provider        string    `json:"provider"`
	ObservedAt      *time.Time `json:"observed_at,omitempty"`
	Message         string    `json:"message,omitempty"`
	Metric          string    `json:"metric,omitempty"`
	ResourceID      uint      `json:"resource_id,omitempty"`
}

// StatusSample is host/check status.
type StatusSample struct {
	State      string     `json:"state"`
	Quality    string     `json:"quality"`
	Provider   string     `json:"provider"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	Message    string     `json:"message,omitempty"`
}

// State builds a live snapshot for the current map revision.
func State(ctx context.Context, db *gorm.DB, id uint, deps LiveDeps) (*StateSnapshot, error) {
	dto, err := Get(db, id)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if deps.Now != nil {
		now = deps.Now().UTC()
	}
	freshFor := deps.FreshFor
	if freshFor <= 0 {
		freshFor = DefaultFreshFor
	}
	rateWindow := deps.RateWindow
	if rateWindow == "" {
		rateWindow = "5m"
	}

	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		return nil, err
	}

	out := &StateSnapshot{
		MapID:       dto.ID,
		Revision:    dto.CurrentRevision,
		GeneratedAt: now,
		Nodes:       map[string]NodeState{},
		Edges:       map[string]EdgeState{},
		Providers:   map[string]ProviderHealth{},
	}

	// Resolve inventory for joins (mgmt IP / FQDN / ifName).
	ifaceByID, deviceByID, err := loadInventoryForDoc(db, dto.Document)
	if err != nil {
		return nil, err
	}

	preferNative := deps.PreferNative
	if settings.NativeMonitorEnabled != nil && *settings.NativeMonitorEnabled {
		preferNative = true
	}
	out.Providers["native"] = queryEdgeMetricsNative(ctx, deps.Native, preferNative, dto.Document, rateWindow, now, freshFor, out.Edges)
	out.Providers["prometheus"] = queryEdgeMetrics(ctx, deps.PromQL, dto.Document, ifaceByID, deviceByID, settings.DefaultDomain, rateWindow, now, freshFor, out.Edges, preferNative)
	out.Providers["icinga"] = queryNodeIcinga(ctx, deps.Icinga, dto.Document, deviceByID, settings.DefaultDomain, out.Nodes)
	out.Providers["librenms"] = queryNodeLibreNMS(ctx, deps.LibreNMS, dto.Document, deviceByID, out.Nodes)
	out.Providers["native_checks"] = queryNodeNativeChecks(ctx, db, settings, dto.Document, deviceByID, out.Nodes)
	return out, nil
}

func loadInventoryForDoc(db *gorm.DB, doc Document) (map[uint]models.Interface, map[uint]models.Device, error) {
	ifaceIDs := map[uint]struct{}{}
	deviceIDs := map[uint]struct{}{}
	for _, n := range doc.Nodes {
		if n.Resource != nil && n.Resource.Kind == "device" && n.Resource.ID != 0 {
			deviceIDs[n.Resource.ID] = struct{}{}
		}
		if n.Data.DeviceID != 0 {
			deviceIDs[n.Data.DeviceID] = struct{}{}
		}
	}
	for _, e := range doc.Edges {
		if e.Bindings == nil {
			continue
		}
		if e.Bindings.SourceToTarget != nil && e.Bindings.SourceToTarget.ResourceID != 0 {
			ifaceIDs[e.Bindings.SourceToTarget.ResourceID] = struct{}{}
		}
		if e.Bindings.TargetToSource != nil && e.Bindings.TargetToSource.ResourceID != 0 {
			ifaceIDs[e.Bindings.TargetToSource.ResourceID] = struct{}{}
		}
	}
	ifaceByID := map[uint]models.Interface{}
	if len(ifaceIDs) > 0 {
		ids := keys(ifaceIDs)
		var ifaces []models.Interface
		if err := db.Where("id IN ?", ids).Find(&ifaces).Error; err != nil {
			return nil, nil, err
		}
		for _, iface := range ifaces {
			ifaceByID[iface.ID] = iface
			deviceIDs[iface.DeviceID] = struct{}{}
		}
	}
	deviceByID := map[uint]models.Device{}
	if len(deviceIDs) > 0 {
		ids := keys(deviceIDs)
		var devices []models.Device
		if err := db.Where("id IN ?", ids).Find(&devices).Error; err != nil {
			return nil, nil, err
		}
		for _, d := range devices {
			deviceByID[d.ID] = d
		}
	}
	return ifaceByID, deviceByID, nil
}

func queryEdgeMetricsNative(
	ctx context.Context,
	client *promql.Client,
	enabled bool,
	doc Document,
	rateWindow string,
	now time.Time,
	freshFor time.Duration,
	edges map[string]EdgeState,
) ProviderHealth {
	if !enabled {
		return ProviderHealth{OK: true, Skipped: true, Optional: true, Error: "native monitor feature flag is off"}
	}
	if client == nil || client.BaseURL == "" {
		return ProviderHealth{OK: false, Skipped: true, Optional: true, Error: "victoria metrics URL is not configured"}
	}
	providerErr := ""
	okAny := false
	filled := 0
	for _, e := range doc.Edges {
		if e.Bindings == nil {
			continue
		}
		es := edges[e.ID]
		if b := e.Bindings.SourceToTarget; b != nil {
			if s := resolveNativeMetric(ctx, client, b, e.CapacityBps, e.CapacityMode, rateWindow, now, freshFor, &providerErr, &okAny); s != nil && hasUsableSample(s) {
				es.SourceToTarget = s
				filled++
			}
		}
		if b := e.Bindings.TargetToSource; b != nil {
			if s := resolveNativeMetric(ctx, client, b, e.CapacityBps, e.CapacityMode, rateWindow, now, freshFor, &providerErr, &okAny); s != nil && hasUsableSample(s) {
				es.TargetToSource = s
				filled++
			}
		}
		if es.SourceToTarget != nil || es.TargetToSource != nil {
			edges[e.ID] = es
		}
	}
	if filled == 0 && providerErr != "" {
		return ProviderHealth{OK: false, Optional: true, Error: providerErr}
	}
	if filled == 0 {
		return ProviderHealth{OK: true, Optional: true, Skipped: true, Error: "no native series for map bindings"}
	}
	if providerErr != "" {
		return ProviderHealth{OK: true, Optional: true, Error: providerErr}
	}
	return ProviderHealth{OK: true, Optional: true}
}

func hasUsableSample(s *MetricSample) bool {
	if s == nil {
		return false
	}
	return s.Quality == QualityFresh || s.Quality == QualityStale
}

func queryEdgeMetrics(
	ctx context.Context,
	client *promql.Client,
	doc Document,
	ifaceByID map[uint]models.Interface,
	deviceByID map[uint]models.Device,
	defaultDomain string,
	rateWindow string,
	now time.Time,
	freshFor time.Duration,
	edges map[string]EdgeState,
	skipFilledByNative bool,
) ProviderHealth {
	if client == nil || client.BaseURL == "" {
		for _, e := range doc.Edges {
			if e.Bindings == nil {
				continue
			}
			es := edges[e.ID]
			if e.Bindings.SourceToTarget != nil && es.SourceToTarget == nil {
				es.SourceToTarget = metricError(e.Bindings.SourceToTarget, "prometheus query URL is not configured")
			}
			if e.Bindings.TargetToSource != nil && es.TargetToSource == nil {
				es.TargetToSource = metricError(e.Bindings.TargetToSource, "prometheus query URL is not configured")
			}
			if es.SourceToTarget != nil || es.TargetToSource != nil {
				edges[e.ID] = es
			}
		}
		return ProviderHealth{OK: false, Skipped: true, Error: "prometheus query URL is not configured"}
	}

	providerErr := ""
	okAny := false
	for _, e := range doc.Edges {
		if e.Bindings == nil {
			continue
		}
		es := edges[e.ID]
		if b := e.Bindings.SourceToTarget; b != nil {
			if !(skipFilledByNative && hasUsableSample(es.SourceToTarget)) {
				es.SourceToTarget = resolveMetric(ctx, client, b, e.CapacityBps, e.CapacityMode, ifaceByID, deviceByID, defaultDomain, rateWindow, now, freshFor, &providerErr, &okAny)
			}
		}
		if b := e.Bindings.TargetToSource; b != nil {
			if !(skipFilledByNative && hasUsableSample(es.TargetToSource)) {
				es.TargetToSource = resolveMetric(ctx, client, b, e.CapacityBps, e.CapacityMode, ifaceByID, deviceByID, defaultDomain, rateWindow, now, freshFor, &providerErr, &okAny)
			}
		}
		if es.SourceToTarget != nil || es.TargetToSource != nil {
			edges[e.ID] = es
		}
	}
	if providerErr != "" && !okAny {
		return ProviderHealth{OK: false, Error: providerErr}
	}
	if providerErr != "" {
		return ProviderHealth{OK: true, Error: providerErr}
	}
	return ProviderHealth{OK: true}
}

func resolveNativeMetric(
	ctx context.Context,
	client *promql.Client,
	b *MetricBinding,
	capacityBps int64,
	capacityMode string,
	rateWindow string,
	now time.Time,
	freshFor time.Duration,
	providerErr *string,
	okAny *bool,
) *MetricSample {
	alias, query, err := catalog.NativeInstantQuery(b.Metric, b.ResourceID, rateWindow)
	if err != nil {
		return &MetricSample{
			Quality:    QualityError,
			Provider:   "native",
			Message:    err.Error(),
			Metric:     b.Metric,
			ResourceID: b.ResourceID,
		}
	}
	res, err := client.Instant(ctx, query, time.Time{})
	if err != nil {
		*providerErr = err.Error()
		return &MetricSample{
			Quality:    QualityError,
			Provider:   "native",
			Message:    err.Error(),
			Metric:     alias,
			ResourceID: b.ResourceID,
		}
	}
	*okAny = true
	if len(res.Samples) == 0 {
		return &MetricSample{
			Quality:    QualityMissing,
			Provider:   "native",
			Message:    "no matching native series",
			Metric:     alias,
			ResourceID: b.ResourceID,
			Unit:       catalog.UnitFor(alias),
		}
	}
	s := res.Samples[0]
	val := s.Value
	obs := s.Timestamp
	quality := QualityFresh
	if obs.IsZero() {
		obs = now
	}
	if now.Sub(obs) > freshFor {
		quality = QualityStale
	}
	out := &MetricSample{
		Value:      &val,
		Unit:       catalog.UnitFor(alias),
		Quality:    quality,
		Provider:   "native",
		ObservedAt: &obs,
		Metric:     alias,
		ResourceID: b.ResourceID,
	}
	if isRateMetric(alias) {
		cap := capacityBps
		if capacityMode != "override" || cap <= 0 {
			cap = lookupNativeSpeed(ctx, client, b.ResourceID, rateWindow)
		}
		if cap > 0 && !math.IsNaN(val) && !math.IsInf(val, 0) {
			pct := 100 * val / float64(cap)
			out.UtilizationPct = &pct
		}
	}
	return out
}

func lookupNativeSpeed(ctx context.Context, client *promql.Client, resourceID uint, rateWindow string) int64 {
	_, query, err := catalog.NativeInstantQuery(catalog.MetricInterfaceSpeed, resourceID, rateWindow)
	if err != nil {
		return 0
	}
	res, err := client.Instant(ctx, query, time.Time{})
	if err != nil || len(res.Samples) == 0 {
		return 0
	}
	v := res.Samples[0].Value
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return int64(v)
}

func resolveMetric(
	ctx context.Context,
	client *promql.Client,
	b *MetricBinding,
	capacityBps int64,
	capacityMode string,
	ifaceByID map[uint]models.Interface,
	deviceByID map[uint]models.Device,
	defaultDomain string,
	rateWindow string,
	now time.Time,
	freshFor time.Duration,
	providerErr *string,
	okAny *bool,
) *MetricSample {
	target, msg := seriesTargetForInterface(b.ResourceID, ifaceByID, deviceByID, defaultDomain)
	if target == nil {
		return &MetricSample{
			Quality:    QualityMissing,
			Provider:   "prometheus",
			Message:    msg,
			Metric:     b.Metric,
			ResourceID: b.ResourceID,
		}
	}
	alias, query, err := catalog.InstantQuery(b.Metric, *target, rateWindow)
	if err != nil {
		return &MetricSample{
			Quality:    QualityError,
			Provider:   "prometheus",
			Message:    err.Error(),
			Metric:     b.Metric,
			ResourceID: b.ResourceID,
		}
	}
	res, err := client.Instant(ctx, query, time.Time{})
	if err != nil {
		*providerErr = err.Error()
		return &MetricSample{
			Quality:    QualityError,
			Provider:   "prometheus",
			Message:    err.Error(),
			Metric:     alias,
			ResourceID: b.ResourceID,
		}
	}
	*okAny = true
	if len(res.Samples) == 0 {
		return &MetricSample{
			Quality:    QualityMissing,
			Provider:   "prometheus",
			Message:    "no matching series",
			Metric:     alias,
			ResourceID: b.ResourceID,
			Unit:       catalog.UnitFor(alias),
		}
	}
	s := res.Samples[0]
	val := s.Value
	obs := s.Timestamp
	quality := QualityFresh
	if obs.IsZero() {
		obs = now
	}
	if now.Sub(obs) > freshFor {
		quality = QualityStale
	}
	out := &MetricSample{
		Value:      &val,
		Unit:       catalog.UnitFor(alias),
		Quality:    quality,
		Provider:   "prometheus",
		ObservedAt: &obs,
		Metric:     alias,
		ResourceID: b.ResourceID,
	}
	if isRateMetric(alias) {
		cap := capacityBps
		if capacityMode != "override" || cap <= 0 {
			cap = lookupSpeed(ctx, client, *target, rateWindow)
		}
		if cap > 0 && !math.IsNaN(val) && !math.IsInf(val, 0) {
			pct := 100 * val / float64(cap)
			out.UtilizationPct = &pct
		}
	}
	return out
}

func lookupSpeed(ctx context.Context, client *promql.Client, target catalog.SeriesTarget, rateWindow string) int64 {
	_, query, err := catalog.InstantQuery(catalog.MetricInterfaceSpeed, target, rateWindow)
	if err != nil {
		return 0
	}
	res, err := client.Instant(ctx, query, time.Time{})
	if err != nil || len(res.Samples) == 0 {
		return 0
	}
	v := res.Samples[0].Value
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return int64(v)
}

func isRateMetric(alias string) bool {
	switch alias {
	case catalog.MetricInterfaceTxBps, catalog.MetricInterfaceRxBps:
		return true
	default:
		return false
	}
}

func seriesTargetForInterface(
	ifaceID uint,
	ifaceByID map[uint]models.Interface,
	deviceByID map[uint]models.Device,
	defaultDomain string,
) (*catalog.SeriesTarget, string) {
	iface, ok := ifaceByID[ifaceID]
	if !ok {
		return nil, "interface not found in inventory"
	}
	dev, ok := deviceByID[iface.DeviceID]
	if !ok {
		return nil, "device not found for interface"
	}
	ip := primaryIP(dev.PrimaryIPv4)
	fqdn := util.FormatName(defaultDomain, dev.Name)
	if ip == "" && fqdn == "" {
		return nil, "device has no management IP or name for Prometheus join"
	}
	return &catalog.SeriesTarget{
		Instance: ip,
		Device:   fqdn,
		IfName:   iface.Name,
		IfDescr:  iface.Name,
		IfAlias:  iface.Label,
	}, ""
}

func primaryIP(cidr string) string {
	ip := strings.TrimSpace(strings.Split(cidr, "/")[0])
	if ip == "" {
		return ""
	}
	if parsed := net.ParseIP(ip); parsed == nil {
		return ""
	}
	return ip
}

func metricError(b *MetricBinding, msg string) *MetricSample {
	return &MetricSample{
		Quality:    QualityError,
		Provider:   "prometheus",
		Message:    msg,
		Metric:     b.Metric,
		ResourceID: b.ResourceID,
	}
}

func queryNodeIcinga(
	ctx context.Context,
	client *icingastatus.Client,
	doc Document,
	deviceByID map[uint]models.Device,
	defaultDomain string,
	nodes map[string]NodeState,
) ProviderHealth {
	ensureNodes(doc, nodes, deviceByID)
	if client == nil || !client.Configured() {
		for id, ns := range nodes {
			if ns.Status == nil {
				ns.Status = &StatusSample{
					State:    "unknown",
					Quality:  QualityMissing,
					Provider: "icinga",
					Message:  "icinga API URL is not configured",
				}
				nodes[id] = ns
			}
		}
		return ProviderHealth{OK: false, Skipped: true, Error: "icinga API URL is not configured"}
	}

	var names []string
	nodeByHost := map[string][]string{}
	for _, n := range doc.Nodes {
		if !isDeviceNode(n) {
			continue
		}
		devID := deviceIDOf(n)
		dev, ok := deviceByID[devID]
		if !ok {
			ns := nodes[n.ID]
			ns.Status = &StatusSample{
				State:    "unknown",
				Quality:  QualityMissing,
				Provider: "icinga",
				Message:  "device not found in inventory",
			}
			nodes[n.ID] = ns
			continue
		}
		host := util.FormatName(defaultDomain, dev.Name)
		names = append(names, host)
		nodeByHost[host] = append(nodeByHost[host], n.ID)
	}
	hosts, err := client.HostsByNames(ctx, names)
	if err != nil {
		for id, ns := range nodes {
			ns.Status = &StatusSample{
				State:    "unknown",
				Quality:  QualityError,
				Provider: "icinga",
				Message:  err.Error(),
			}
			nodes[id] = ns
		}
		return ProviderHealth{OK: false, Error: err.Error()}
	}
	found := map[string]icingastatus.HostStatus{}
	for _, h := range hosts {
		found[h.Name] = h
	}
	for host, nodeIDs := range nodeByHost {
		h, ok := found[host]
		for _, id := range nodeIDs {
			ns := nodes[id]
			if !ok {
				ns.Status = &StatusSample{
					State:    "unknown",
					Quality:  QualityMissing,
					Provider: "icinga",
					Message:  "host object not found",
				}
			} else {
				obs := h.LastHardChange
				ns.Status = &StatusSample{
					State:      h.StateText,
					Quality:    QualityFresh,
					Provider:   "icinga",
					ObservedAt: &obs,
					Message:    h.Output,
				}
			}
			nodes[id] = ns
		}
	}
	return ProviderHealth{OK: true}
}

func queryNodeLibreNMS(
	ctx context.Context,
	client *librenmsstatus.Client,
	doc Document,
	deviceByID map[uint]models.Device,
	nodes map[string]NodeState,
) ProviderHealth {
	ensureNodes(doc, nodes, deviceByID)
	optional := true
	if client == nil || !client.Configured() {
		return ProviderHealth{OK: true, Optional: optional, Skipped: true, Error: "libreNMS API is not configured"}
	}
	var lastErr string
	okAny := false
	for _, n := range doc.Nodes {
		devID := deviceIDOf(n)
		dev, ok := deviceByID[devID]
		if !ok || dev.LibrenmsID == 0 {
			continue
		}
		ns := nodes[n.ID]
		ns.LibrenmsID = dev.LibrenmsID
		st, err := client.DeviceByID(ctx, dev.LibrenmsID)
		if err != nil {
			lastErr = err.Error()
			ns.LibreNMS = &StatusSample{
				State:    "unknown",
				Quality:  QualityError,
				Provider: "librenms",
				Message:  err.Error(),
			}
			nodes[n.ID] = ns
			continue
		}
		okAny = true
		if st == nil {
			ns.LibreNMS = &StatusSample{
				State:    "unknown",
				Quality:  QualityMissing,
				Provider: "librenms",
				Message:  "device not found in libreNMS",
			}
		} else {
			ns.LibreNMS = &StatusSample{
				State:    st.StatusText,
				Quality:  QualityFresh,
				Provider: "librenms",
				Message:  st.Hostname,
			}
		}
		nodes[n.ID] = ns
	}
	if lastErr != "" && !okAny {
		return ProviderHealth{OK: false, Optional: optional, Error: lastErr}
	}
	return ProviderHealth{OK: true, Optional: optional, Error: lastErr}
}

// queryNodeNativeChecks attaches per-device active/SNMP check summaries.
// Multiple perspectives are preserved in the message; worst non-stale state
// is used for StatusSample.State. Stale-only → quality stale, not down.
func queryNodeNativeChecks(
	ctx context.Context,
	db *gorm.DB,
	settings *models.Settings,
	doc Document,
	deviceByID map[uint]models.Device,
	nodes map[string]NodeState,
) ProviderHealth {
	enabled := settings.NativeMonitorEnabled != nil && *settings.NativeMonitorEnabled
	activeOn := settings.ActiveChecksEnabled != nil && *settings.ActiveChecksEnabled
	if !enabled && !activeOn {
		return ProviderHealth{OK: true, Skipped: true, Optional: true, Error: "native/active checks disabled"}
	}
	ensureNodes(doc, nodes, deviceByID)
	any := false
	for _, n := range doc.Nodes {
		devID := deviceIDOf(n)
		if devID == 0 {
			continue
		}
		st, err := monitor.ResourceCheckStatus(ctx, db, "device", devID)
		if err != nil {
			ns := nodes[n.ID]
			ns.Native = &StatusSample{
				State:    active.StateUnknown,
				Quality:  QualityError,
				Provider: "native",
				Message:  err.Error(),
			}
			nodes[n.ID] = ns
			continue
		}
		if len(st.Checks) == 0 {
			continue
		}
		any = true
		quality := QualityFresh
		state := st.Summary.WorstState
		if st.Summary.PerspectiveN == 0 {
			quality = QualityMissing
			state = active.StateUnknown
		} else if st.Summary.StaleN > 0 && st.Summary.StaleN == st.Summary.PerspectiveN {
			quality = QualityStale
			state = active.StateStale
		}
		msg := st.Summary.Note
		parts := make([]string, 0, st.Summary.PerspectiveN)
		for _, ch := range st.Checks {
			for _, p := range ch.Perspectives {
				parts = append(parts, ch.CheckType+"@"+p.PerspectiveID+"="+p.State)
			}
		}
		if len(parts) > 0 {
			if msg != "" {
				msg += "; "
			}
			msg += strings.Join(parts, ", ")
		}
		ns := nodes[n.ID]
		ns.Native = &StatusSample{
			State:    state,
			Quality:  quality,
			Provider: "native",
			Message:  msg,
		}
		nodes[n.ID] = ns
	}
	if !any {
		return ProviderHealth{OK: true, Skipped: true, Optional: true, Error: "no native checks for map devices"}
	}
	return ProviderHealth{OK: true, Optional: true}
}

func ensureNodes(doc Document, nodes map[string]NodeState, deviceByID map[uint]models.Device) {
	for _, n := range doc.Nodes {
		if !isDeviceNode(n) {
			continue
		}
		ns, ok := nodes[n.ID]
		if !ok {
			ns = NodeState{}
		}
		if n.Resource != nil {
			ns.Resource = n.Resource
		} else if id := deviceIDOf(n); id != 0 {
			ns.Resource = &Resource{Kind: "device", ID: id}
		}
		if id := deviceIDOf(n); id != 0 {
			if d, ok := deviceByID[id]; ok && d.LibrenmsID != 0 {
				ns.LibrenmsID = d.LibrenmsID
			}
		}
		nodes[n.ID] = ns
	}
}

func isDeviceNode(n Node) bool {
	return n.Kind == "" || n.Kind == "device"
}

func deviceIDOf(n Node) uint {
	if !isDeviceNode(n) {
		return 0
	}
	if n.Resource != nil && n.Resource.Kind == "device" && n.Resource.ID != 0 {
		return n.Resource.ID
	}
	return n.Data.DeviceID
}

func keys(m map[uint]struct{}) []uint {
	out := make([]uint, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	return out
}
