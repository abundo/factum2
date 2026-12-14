package dashboard

import (
	"fmt"
	"strings"
)

// Document is the versioned dashboard JSON stored in monitor_dashboard_revisions.
// Not Grafana-compatible; Factum-native schema only.
type Document struct {
	SchemaVersion int        `json:"schemaVersion"`
	Title         string     `json:"title"`
	Time          TimeRange  `json:"time"`
	Variables     []Variable `json:"variables"`
	Panels        []Panel    `json:"panels"`
}

// TimeRange is the default dashboard window / refresh.
type TimeRange struct {
	From    string `json:"from"`    // e.g. now-6h, or RFC3339
	To      string `json:"to"`      // e.g. now
	Refresh string `json:"refresh"` // e.g. 30s, off
}

// Variable is a typed dashboard variable (resource picker, etc.).
type Variable struct {
	Name    string `json:"name"`
	Type    string `json:"type"` // resource | text
	Kind    string `json:"kind,omitempty"`
	Default any    `json:"default,omitempty"`
	Label   string `json:"label,omitempty"`
}

// Panel is one graph / stat / timeline cell.
type Panel struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"` // timeseries | area | stat | state_timeline
	Title     string     `json:"title"`
	Grid      GridPos    `json:"grid"`
	Unit      string     `json:"unit,omitempty"`
	Query     PanelQuery `json:"query"`
	Drilldown *Drilldown `json:"drilldown,omitempty"`
}

// GridPos is a 24-column grid placement.
type GridPos struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// PanelQuery binds a panel to catalog/native/prometheus metrics or hard-state.
type PanelQuery struct {
	Source         string `json:"source"` // native | prometheus | catalog | hard_state
	Metric         string `json:"metric,omitempty"`
	ResourceKind   string `json:"resourceKind,omitempty"`
	ResourceID     uint   `json:"resourceId,omitempty"`
	ResourceIDVar  string `json:"resourceIdVar,omitempty"`
	CheckType      string `json:"checkType,omitempty"`
	PerspectiveID  string `json:"perspectiveId,omitempty"`
	RateWindow     string `json:"rateWindow,omitempty"`
}

// Drilldown links a panel click to a resource page.
type Drilldown struct {
	Kind string `json:"kind"` // device | interface | service
	Path string `json:"path"` // e.g. /monitoring/resources/device/${id}
}

// EmptyDocument returns a minimal valid document.
func EmptyDocument(title string) Document {
	return Document{
		SchemaVersion: 1,
		Title:         title,
		Time:          TimeRange{From: "now-6h", To: "now", Refresh: "30s"},
		Variables:     []Variable{},
		Panels:        []Panel{},
	}
}

func normalizeDocument(doc *Document, title string) error {
	if doc == nil {
		return fmt.Errorf("document is required")
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = 1
	}
	if doc.SchemaVersion != 1 {
		return fmt.Errorf("unsupported document schemaVersion %d", doc.SchemaVersion)
	}
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = title
	}
	if doc.Time.From == "" {
		doc.Time.From = "now-6h"
	}
	if doc.Time.To == "" {
		doc.Time.To = "now"
	}
	if doc.Variables == nil {
		doc.Variables = []Variable{}
	}
	if doc.Panels == nil {
		doc.Panels = []Panel{}
	}
	seen := map[string]bool{}
	for i := range doc.Panels {
		p := &doc.Panels[i]
		if strings.TrimSpace(p.ID) == "" {
			return fmt.Errorf("panel[%d]: id is required", i)
		}
		if seen[p.ID] {
			return fmt.Errorf("duplicate panel id %q", p.ID)
		}
		seen[p.ID] = true
		switch p.Type {
		case "timeseries", "area", "stat", "state_timeline":
		case "":
			p.Type = "timeseries"
		default:
			return fmt.Errorf("panel %q: unknown type %q", p.ID, p.Type)
		}
		if p.Grid.W <= 0 {
			p.Grid.W = 12
		}
		if p.Grid.H <= 0 {
			p.Grid.H = 8
		}
		if p.Query.Source == "" {
			p.Query.Source = "native"
		}
	}
	return nil
}

// BuiltinDeviceDocument is the built-in device resource page layout.
func BuiltinDeviceDocument(deviceID uint) Document {
	id := deviceID
	return Document{
		SchemaVersion: 1,
		Title:         "Device",
		Time:          TimeRange{From: "now-6h", To: "now", Refresh: "30s"},
		Variables:     []Variable{{Name: "device", Type: "resource", Kind: "device", Default: id}},
		Panels: []Panel{
			{
				ID: "avail", Type: "stat", Title: "Availability (observed)",
				Grid: GridPos{X: 0, Y: 0, W: 6, H: 4}, Unit: "percent",
				Query: PanelQuery{Source: "hard_state", ResourceKind: "device", ResourceID: id},
			},
			{
				ID: "state", Type: "state_timeline", Title: "Hard state",
				Grid: GridPos{X: 6, Y: 0, W: 18, H: 4},
				Query: PanelQuery{Source: "hard_state", ResourceKind: "device", ResourceID: id},
			},
			{
				ID: "checks", Type: "stat", Title: "Check status",
				Grid: GridPos{X: 0, Y: 4, W: 24, H: 4},
				Query: PanelQuery{Source: "hard_state", ResourceKind: "device", ResourceID: id, Metric: "summary"},
			},
		},
	}
}

// BuiltinInterfaceDocument is the built-in interface resource page layout.
func BuiltinInterfaceDocument(ifaceID uint) Document {
	return Document{
		SchemaVersion: 1,
		Title:         "Interface",
		Time:          TimeRange{From: "now-6h", To: "now", Refresh: "30s"},
		Variables:     []Variable{{Name: "interface", Type: "resource", Kind: "interface", Default: ifaceID}},
		Panels: []Panel{
			{
				ID: "tx", Type: "area", Title: "Transmit",
				Grid: GridPos{X: 0, Y: 0, W: 12, H: 8}, Unit: "bps",
				Query: PanelQuery{Source: "native", Metric: "interface_tx_bps", ResourceKind: "interface", ResourceID: ifaceID},
			},
			{
				ID: "rx", Type: "area", Title: "Receive",
				Grid: GridPos{X: 12, Y: 0, W: 12, H: 8}, Unit: "bps",
				Query: PanelQuery{Source: "native", Metric: "interface_rx_bps", ResourceKind: "interface", ResourceID: ifaceID},
			},
			{
				ID: "oper", Type: "state_timeline", Title: "Operational",
				Grid: GridPos{X: 0, Y: 8, W: 24, H: 4}, Unit: "ratio",
				Query: PanelQuery{Source: "native", Metric: "interface_oper_up", ResourceKind: "interface", ResourceID: ifaceID},
			},
		},
	}
}

// BuiltinServiceDocument is a thin service availability page.
func BuiltinServiceDocument(serviceID uint) Document {
	return Document{
		SchemaVersion: 1,
		Title:         "Service",
		Time:          TimeRange{From: "now-24h", To: "now", Refresh: "60s"},
		Variables:     []Variable{{Name: "service", Type: "resource", Kind: "service", Default: serviceID}},
		Panels: []Panel{
			{
				ID: "avail", Type: "stat", Title: "Availability (observed)",
				Grid: GridPos{X: 0, Y: 0, W: 8, H: 4}, Unit: "percent",
				Query: PanelQuery{Source: "hard_state", ResourceKind: "service", ResourceID: serviceID},
			},
			{
				ID: "state", Type: "state_timeline", Title: "Hard state",
				Grid: GridPos{X: 8, Y: 0, W: 16, H: 4},
				Query: PanelQuery{Source: "hard_state", ResourceKind: "service", ResourceID: serviceID},
			},
		},
	}
}
