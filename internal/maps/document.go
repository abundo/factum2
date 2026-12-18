package maps

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
)

// CurrentDocumentSchemaVersion is the schemaVersion written for new maps.
const CurrentDocumentSchemaVersion = 1

// Document is the schemaVersioned weathermap layout (RFC §10.3).
// Never store live measurements here.
type Document struct {
	SchemaVersion int             `json:"schemaVersion"`
	Name          string          `json:"name,omitempty"`
	Nodes         []Node          `json:"nodes"`
	Edges         []Edge          `json:"edges"`
	Layers        []Layer         `json:"layers,omitempty"`
	Viewport      *Viewport       `json:"viewport,omitempty"`
	Extra         json.RawMessage `json:"-"`
}

type Node struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Resource *Resource  `json:"resource,omitempty"`
	// Position is canvas coords, or relative to ParentID when set (Vue Flow parentNode).
	Position Position `json:"position"`
	Label    string   `json:"label,omitempty"`
	// ParentID nests this node under a shape so moving the shape moves children.
	// Parent must be kind=shape; empty means top-level. Position is then relative.
	ParentID string `json:"parentId,omitempty"`
	// ZIndex is paint order (higher draws above). Omitted/0 is fine for legacy docs.
	ZIndex int      `json:"zIndex,omitempty"`
	Data   NodeData `json:"data,omitempty"`
}

type NodeData struct {
	DeviceID    uint       `json:"deviceId,omitempty"`
	DeviceName  string     `json:"deviceName,omitempty"`
	InterfaceID uint       `json:"interfaceId,omitempty"`
	Width       float64    `json:"width,omitempty"`
	Height      float64    `json:"height,omitempty"`
	Ports       []NodePort `json:"ports,omitempty"`
	// Shape is the geometry for kind=shape nodes: rectangle | square |
	// rounded | circle | ellipse | diamond. Empty on device nodes.
	Shape string `json:"shape,omitempty"`
	// FillColor is the device/shape fill (CSS color).
	FillColor string `json:"fillColor,omitempty"`
	// FillOpacity is 0..1 for shape fills (omit = opaque / default).
	FillOpacity *float64 `json:"fillOpacity,omitempty"`
	// StrokeColor is the border color (CSS color).
	StrokeColor string `json:"strokeColor,omitempty"`
	// StrokeStyle: solid | dotted (border).
	StrokeStyle string `json:"strokeStyle,omitempty"`
	// StrokeWidth is the shape border width in px (omit = default).
	StrokeWidth float64 `json:"strokeWidth,omitempty"`
	// Label typography (device name / shape label text).
	FontFamily  string  `json:"fontFamily,omitempty"`
	FontSize    float64 `json:"fontSize,omitempty"`
	FontBold    bool    `json:"fontBold,omitempty"`
	FontItalic  bool    `json:"fontItalic,omitempty"`
	FontColor   string  `json:"fontColor,omitempty"`
	TextBgColor string  `json:"textBgColor,omitempty"`
}

// NodePort is a user-placed connection point on a device box edge.
type NodePort struct {
	ID     string  `json:"id"`
	Side   string  `json:"side"`   // left|right|top|bottom
	Offset float64 `json:"offset"` // 0..1 along the side from top (left/right) or left (top/bottom)
}

type Edge struct {
	ID           string       `json:"id"`
	Source       string       `json:"source"`
	Target       string       `json:"target"`
	SourceHandle string       `json:"sourceHandle,omitempty"`
	TargetHandle string       `json:"targetHandle,omitempty"`
	// AttachSource/Target: center | nearest | fixed (per-end routing; omit = infer).
	AttachSource string       `json:"attachSource,omitempty"`
	AttachTarget string       `json:"attachTarget,omitempty"`
	Kind         string       `json:"kind"`
	TopologyRef  string       `json:"topologyRef,omitempty"`
	Bindings     *EdgeBindSet `json:"bindings,omitempty"`
	CapacityBps  int64        `json:"capacityBps,omitempty"`
	CapacityMode string       `json:"capacityMode,omitempty"`
	Label        string       `json:"label,omitempty"`
	// StrokeColor overrides utilization color when set (CSS color).
	StrokeColor string `json:"strokeColor,omitempty"`
	// StrokeStyle: solid | dotted (connector line).
	StrokeStyle string `json:"strokeStyle,omitempty"`
	// PathType: bezier | simplebezier | straight | step | smoothstep (Vue Flow path geometry).
	PathType string `json:"pathType,omitempty"`
	// Label typography (connector label / live text).
	FontFamily  string  `json:"fontFamily,omitempty"`
	FontSize    float64 `json:"fontSize,omitempty"`
	FontBold    bool    `json:"fontBold,omitempty"`
	FontItalic  bool    `json:"fontItalic,omitempty"`
	FontColor   string  `json:"fontColor,omitempty"`
	TextBgColor string  `json:"textBgColor,omitempty"`
}

type EdgeBindSet struct {
	SourceToTarget *MetricBinding `json:"sourceToTarget,omitempty"`
	TargetToSource *MetricBinding `json:"targetToSource,omitempty"`
}

type MetricBinding struct {
	ResourceID uint   `json:"resourceId"`
	Metric     string `json:"metric"`
}

type Layer struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

type Viewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Resource struct {
	Kind string `json:"kind"`
	ID   uint   `json:"id"`
}

// EmptyDocument returns a valid schemaVersion 1 document.
func EmptyDocument(name string) Document {
	return Document{
		SchemaVersion: CurrentDocumentSchemaVersion,
		Name:          name,
		Nodes:         []Node{},
		Edges:         []Edge{},
		Layers: []Layer{
			{ID: "traffic", Kind: "utilization", Enabled: true},
		},
		Viewport: &Viewport{X: 0, Y: 0, Zoom: 1},
	}
}

func normalizeDocument(doc *Document, fallbackName string) error {
	if doc == nil {
		return errf(http.StatusBadRequest, ReasonInvalid, "document is required")
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = CurrentDocumentSchemaVersion
	}
	if doc.SchemaVersion != CurrentDocumentSchemaVersion {
		return errf(http.StatusBadRequest, ReasonInvalid, "unsupported schemaVersion %d", doc.SchemaVersion)
	}
	if strings.TrimSpace(doc.Name) == "" {
		doc.Name = fallbackName
	}
	if doc.Nodes == nil {
		doc.Nodes = []Node{}
	}
	if doc.Edges == nil {
		doc.Edges = []Edge{}
	}
	seenNodes := map[string]struct{}{}
	nodeKind := map[string]string{}
	for i := range doc.Nodes {
		n := &doc.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		if n.ID == "" {
			return errf(http.StatusBadRequest, ReasonInvalid, "node id is required")
		}
		if _, ok := seenNodes[n.ID]; ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "duplicate node id %q", n.ID)
		}
		seenNodes[n.ID] = struct{}{}
		n.Kind = strings.TrimSpace(n.Kind)
		if n.Kind == "" {
			n.Kind = "device"
		}
		switch n.Kind {
		case "device", "shape":
		default:
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q kind must be device|shape", n.ID)
		}
		nodeKind[n.ID] = n.Kind
		if !finiteFloat(n.Position.X) || !finiteFloat(n.Position.Y) {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q coordinates must be finite", n.ID)
		}
		if n.ZIndex < -100000 || n.ZIndex > 100000 {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q zIndex out of range", n.ID)
		}
		if n.Kind == "shape" {
			// Shapes are decorative grouping only — no inventory binding.
			n.Resource = nil
			n.Data.DeviceID = 0
			n.Data.DeviceName = ""
			n.Data.InterfaceID = 0
			n.Data.Ports = nil
			if err := normalizeShapeData(&n.Data, n.ID); err != nil {
				return err
			}
		} else {
			if n.Resource != nil {
				n.Resource.Kind = strings.TrimSpace(n.Resource.Kind)
				if n.Resource.Kind == "" || n.Resource.ID == 0 {
					return errf(http.StatusBadRequest, ReasonInvalid, "node %q resource kind and id are required", n.ID)
				}
			}
			n.Data.Shape = ""
			n.Data.FillOpacity = nil
			n.Data.StrokeWidth = 0
			if err := normalizeNodeLayout(&n.Data, n.ID); err != nil {
				return err
			}
		}
		n.ParentID = strings.TrimSpace(n.ParentID)
	}
	if err := normalizeNodeParents(doc.Nodes, nodeKind); err != nil {
		return err
	}
	seenEdges := map[string]struct{}{}
	for i := range doc.Edges {
		e := &doc.Edges[i]
		e.ID = strings.TrimSpace(e.ID)
		if e.ID == "" {
			return errf(http.StatusBadRequest, ReasonInvalid, "edge id is required")
		}
		if _, ok := seenEdges[e.ID]; ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "duplicate edge id %q", e.ID)
		}
		seenEdges[e.ID] = struct{}{}
		e.Source = strings.TrimSpace(e.Source)
		e.Target = strings.TrimSpace(e.Target)
		if e.Source == "" || e.Target == "" {
			return errf(http.StatusBadRequest, ReasonInvalid, "edge %q source and target are required", e.ID)
		}
		if _, ok := seenNodes[e.Source]; !ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "edge %q source %q is unknown", e.ID, e.Source)
		}
		if _, ok := seenNodes[e.Target]; !ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "edge %q target %q is unknown", e.ID, e.Target)
		}
		if nodeKind[e.Source] != "device" || nodeKind[e.Target] != "device" {
			return errf(http.StatusBadRequest, ReasonInvalid, "edge %q must connect device nodes", e.ID)
		}
		if e.Kind == "" {
			e.Kind = "bidirectional-link"
		}
		if e.Bindings != nil {
			if err := validateMetricBinding(e.ID, "sourceToTarget", e.Bindings.SourceToTarget); err != nil {
				return err
			}
			if err := validateMetricBinding(e.ID, "targetToSource", e.Bindings.TargetToSource); err != nil {
				return err
			}
		}
	}
	if doc.Viewport != nil {
		if !finiteFloat(doc.Viewport.X) || !finiteFloat(doc.Viewport.Y) || !finiteFloat(doc.Viewport.Zoom) {
			return errf(http.StatusBadRequest, ReasonInvalid, "viewport values must be finite")
		}
		if doc.Viewport.Zoom <= 0 {
			return errf(http.StatusBadRequest, ReasonInvalid, "viewport zoom must be positive")
		}
	}
	return nil
}

func validateMetricBinding(edgeID, side string, b *MetricBinding) error {
	if b == nil {
		return nil
	}
	if b.ResourceID == 0 {
		return errf(http.StatusBadRequest, ReasonInvalid, "edge %q %s.resourceId is required", edgeID, side)
	}
	b.Metric = strings.TrimSpace(b.Metric)
	return nil
}

// normalizeNodeParents validates parentId: parent must exist, be a shape, and
// nesting must be acyclic.
func normalizeNodeParents(nodes []Node, nodeKind map[string]string) error {
	parentOf := map[string]string{}
	for i := range nodes {
		n := &nodes[i]
		if n.ParentID == "" {
			continue
		}
		if n.ParentID == n.ID {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q cannot parent itself", n.ID)
		}
		pk, ok := nodeKind[n.ParentID]
		if !ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q parentId %q is unknown", n.ID, n.ParentID)
		}
		if pk != "shape" {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q parentId must reference a shape", n.ID)
		}
		parentOf[n.ID] = n.ParentID
	}
	for id := range parentOf {
		seen := map[string]struct{}{}
		cur := id
		for cur != "" {
			if _, ok := seen[cur]; ok {
				return errf(http.StatusBadRequest, ReasonInvalid, "node %q parentId cycle", id)
			}
			seen[cur] = struct{}{}
			cur = parentOf[cur]
		}
	}
	return nil
}

func normalizeShapeData(data *NodeData, nodeID string) error {
	if data == nil {
		return errf(http.StatusBadRequest, ReasonInvalid, "node %q shape data is required", nodeID)
	}
	data.Shape = strings.ToLower(strings.TrimSpace(data.Shape))
	switch data.Shape {
	case "rectangle", "square", "rounded", "circle", "ellipse", "diamond":
	case "":
		data.Shape = "rectangle"
	default:
		return errf(http.StatusBadRequest, ReasonInvalid, "node %q shape must be rectangle|square|rounded|circle|ellipse|diamond", nodeID)
	}
	if data.Width == 0 {
		data.Width = 240
	}
	if data.Height == 0 {
		data.Height = 160
	}
	if !finiteFloat(data.Width) || data.Width < 40 || data.Width > 2000 {
		return errf(http.StatusBadRequest, ReasonInvalid, "node %q width must be between 40 and 2000", nodeID)
	}
	if !finiteFloat(data.Height) || data.Height < 40 || data.Height > 2000 {
		return errf(http.StatusBadRequest, ReasonInvalid, "node %q height must be between 40 and 2000", nodeID)
	}
	if data.Shape == "square" || data.Shape == "circle" {
		side := data.Width
		if data.Height > side {
			side = data.Height
		}
		data.Width = side
		data.Height = side
	}
	if data.StrokeStyle != "" && data.StrokeStyle != "solid" && data.StrokeStyle != "dotted" {
		return errf(http.StatusBadRequest, ReasonInvalid, "node %q strokeStyle must be solid|dotted", nodeID)
	}
	if data.StrokeWidth != 0 {
		if !finiteFloat(data.StrokeWidth) || data.StrokeWidth < 1 || data.StrokeWidth > 24 {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q strokeWidth must be between 1 and 24", nodeID)
		}
	}
	if data.FillOpacity != nil {
		o := *data.FillOpacity
		if !finiteFloat(o) || o < 0 || o > 1 {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q fillOpacity must be between 0 and 1", nodeID)
		}
	}
	return nil
}

func normalizeNodeLayout(data *NodeData, nodeID string) error {
	if data == nil {
		return nil
	}
	if data.Width != 0 {
		if !finiteFloat(data.Width) || data.Width < 80 || data.Width > 800 {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q width must be between 80 and 800", nodeID)
		}
	}
	if data.Height != 0 {
		if !finiteFloat(data.Height) || data.Height < 48 || data.Height > 600 {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q height must be between 48 and 600", nodeID)
		}
	}
	if len(data.Ports) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := data.Ports[:0]
	for _, p := range data.Ports {
		p.ID = strings.TrimSpace(p.ID)
		p.Side = strings.TrimSpace(p.Side)
		if p.ID == "" {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q port id is required", nodeID)
		}
		if _, ok := seen[p.ID]; ok {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q duplicate port id %q", nodeID, p.ID)
		}
		seen[p.ID] = struct{}{}
		switch p.Side {
		case "left", "right", "top", "bottom":
		default:
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q port %q side must be left|right|top|bottom", nodeID, p.ID)
		}
		if !finiteFloat(p.Offset) {
			return errf(http.StatusBadRequest, ReasonInvalid, "node %q port %q offset must be finite", nodeID, p.ID)
		}
		if p.Offset < 0 {
			p.Offset = 0
		}
		if p.Offset > 1 {
			p.Offset = 1
		}
		out = append(out, p)
	}
	data.Ports = out
	return nil
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v <= 1e15 && v >= -1e15
}

// extractBindings derives relational MapBinding rows from a document.
func extractBindings(mapID uint, revision int, doc Document) []bindingRow {
	var out []bindingRow
	for _, n := range doc.Nodes {
		if n.Resource == nil || n.Resource.ID == 0 {
			continue
		}
		out = append(out, bindingRow{
			MapID:          mapID,
			Revision:       revision,
			VisualObjectID: n.ID,
			ResourceKind:   n.Resource.Kind,
			ResourceID:     n.Resource.ID,
		})
	}
	for _, e := range doc.Edges {
		if e.Bindings == nil {
			continue
		}
		if b := e.Bindings.SourceToTarget; b != nil && b.ResourceID != 0 {
			out = append(out, bindingRow{
				MapID:          mapID,
				Revision:       revision,
				VisualObjectID: e.ID,
				ResourceKind:   "interface",
				ResourceID:     b.ResourceID,
				MetricKey:      b.Metric,
				Direction:      "sourceToTarget",
			})
		}
		if b := e.Bindings.TargetToSource; b != nil && b.ResourceID != 0 {
			out = append(out, bindingRow{
				MapID:          mapID,
				Revision:       revision,
				VisualObjectID: e.ID,
				ResourceKind:   "interface",
				ResourceID:     b.ResourceID,
				MetricKey:      b.Metric,
				Direction:      "targetToSource",
			})
		}
	}
	return out
}

type bindingRow struct {
	MapID          uint
	Revision       int
	VisualObjectID string
	ResourceKind   string
	ResourceID     uint
	MetricKey      string
	Direction      string
}
