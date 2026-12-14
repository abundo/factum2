package dashboard

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/providers/catalog"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// QueryDeps holds PromQL clients for native VM and/or Prometheus.
type QueryDeps struct {
	Native *promql.Client
	PromQL *promql.Client
}

// RangeRequest is a bounded metrics range query.
type RangeRequest struct {
	Source       string        `json:"source"` // native | prometheus | catalog
	Metric       string        `json:"metric"`
	ResourceKind string        `json:"resource_kind"`
	ResourceID   uint          `json:"resource_id"`
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Step         time.Duration `json:"step"`
	RateWindow   string        `json:"rate_window"`
	// RawQuery is admin-only; empty for catalog paths.
	RawQuery string `json:"query"`
}

// SeriesPoint is one CSV/API friendly sample.
type SeriesPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// SeriesOut is one labeled series.
type SeriesOut struct {
	Metric map[string]string `json:"metric"`
	Unit   string            `json:"unit,omitempty"`
	Values []SeriesPoint     `json:"values"`
}

// RangeResponse is the metrics range payload.
type RangeResponse struct {
	Source  string      `json:"source"`
	Metric  string      `json:"metric,omitempty"`
	Unit    string      `json:"unit,omitempty"`
	Series  []SeriesOut `json:"series"`
	Warning string      `json:"warning,omitempty"`
}

// ResolveRange runs a catalog/native/prometheus range query.
func ResolveRange(ctx context.Context, db *gorm.DB, deps QueryDeps, req RangeRequest) (*RangeResponse, error) {
	if req.End.IsZero() {
		req.End = time.Now().UTC()
	}
	if req.Start.IsZero() {
		req.Start = req.End.Add(-6 * time.Hour)
	}
	if !req.End.After(req.Start) {
		return nil, fmt.Errorf("end must be after start")
	}
	if req.Step <= 0 {
		req.Step = autoStep(req.End.Sub(req.Start))
	}
	// Bound: max ~10k points per series window.
	if req.End.Sub(req.Start)/req.Step > 10000 {
		req.Step = req.End.Sub(req.Start) / 5000
	}

	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = "native"
	}

	var query string
	var alias string
	var err error
	unit := catalog.UnitFor(req.Metric)

	switch source {
	case "native":
		if req.ResourceID == 0 {
			return nil, fmt.Errorf("resource_id is required for native metrics")
		}
		alias, query, err = catalog.NativeInstantQuery(req.Metric, req.ResourceID, req.RateWindow)
		if err != nil {
			return nil, err
		}
		if deps.Native == nil || deps.Native.BaseURL == "" {
			return &RangeResponse{Source: source, Metric: alias, Unit: unit, Series: []SeriesOut{}, Warning: "victoria metrics URL is not configured"}, nil
		}
		return runRange(ctx, deps.Native, source, alias, unit, query, req)
	case "prometheus", "catalog":
		if req.RawQuery != "" {
			query = req.RawQuery
			alias = "raw"
		} else {
			tgt, terr := resolveSeriesTarget(ctx, db, req.ResourceKind, req.ResourceID)
			if terr != nil {
				return nil, terr
			}
			alias, query, err = catalog.InstantQuery(req.Metric, tgt, req.RateWindow)
			if err != nil {
				return nil, err
			}
		}
		if deps.PromQL == nil || deps.PromQL.BaseURL == "" {
			return &RangeResponse{Source: source, Metric: alias, Unit: unit, Series: []SeriesOut{}, Warning: "prometheus query URL is not configured"}, nil
		}
		return runRange(ctx, deps.PromQL, source, alias, unit, query, req)
	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
}

func runRange(ctx context.Context, client *promql.Client, source, alias, unit, query string, req RangeRequest) (*RangeResponse, error) {
	res, err := client.Range(ctx, query, req.Start, req.End, req.Step)
	if err != nil {
		return nil, err
	}
	out := &RangeResponse{Source: source, Metric: alias, Unit: unit, Series: make([]SeriesOut, 0, len(res.Series))}
	for _, s := range res.Series {
		pts := make([]SeriesPoint, 0, len(s.Values))
		for _, v := range s.Values {
			pts = append(pts, SeriesPoint{Timestamp: v.Timestamp, Value: v.Value})
		}
		out.Series = append(out.Series, SeriesOut{Metric: s.Metric, Unit: unit, Values: pts})
	}
	return out, nil
}

func autoStep(window time.Duration) time.Duration {
	switch {
	case window <= time.Hour:
		return 15 * time.Second
	case window <= 6*time.Hour:
		return time.Minute
	case window <= 24*time.Hour:
		return 5 * time.Minute
	case window <= 7*24*time.Hour:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

func resolveSeriesTarget(ctx context.Context, db *gorm.DB, kind string, id uint) (catalog.SeriesTarget, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = "interface"
	}
	if kind != "interface" || id == 0 {
		return catalog.SeriesTarget{}, fmt.Errorf("prometheus catalog queries require interface resource_id")
	}
	var iface models.Interface
	if err := db.WithContext(ctx).Take(&iface, id).Error; err != nil {
		return catalog.SeriesTarget{}, fmt.Errorf("interface %d: %w", id, err)
	}
	var dev models.Device
	if err := db.WithContext(ctx).Take(&dev, iface.DeviceID).Error; err != nil {
		return catalog.SeriesTarget{}, fmt.Errorf("device for interface %d: %w", id, err)
	}
	inst := strings.TrimSpace(dev.PrimaryIPv4)
	if i := strings.IndexByte(inst, '/'); i >= 0 {
		inst = inst[:i]
	}
	return catalog.SeriesTarget{
		Instance: inst,
		Device:   strings.TrimSpace(dev.Name),
		IfName:   strings.TrimSpace(iface.Name),
	}, nil
}

// FormatCSV renders series as CSV (timestamp,value[,labels]).
func FormatCSV(res *RangeResponse) string {
	if res == nil {
		return "timestamp,value\n"
	}
	var b strings.Builder
	b.WriteString("timestamp,value,metric\n")
	for _, s := range res.Series {
		label := res.Metric
		if label == "" {
			label = "value"
		}
		for _, p := range s.Values {
			fmt.Fprintf(&b, "%s,%g,%s\n", p.Timestamp.UTC().Format(time.RFC3339), p.Value, label)
		}
	}
	return b.String()
}
