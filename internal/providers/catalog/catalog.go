// Package catalog maps weathermap metric aliases to snmp_exporter / PromQL
// series templates. Factum uint resource IDs are resolved to instance/ifName
// selectors elsewhere; this package only owns the PromQL shapes.
package catalog

import (
	"fmt"
	"strings"
)

// Known metric aliases used in map document bindings (M1+).
const (
	MetricInterfaceTxBps = "interface_tx_bps"
	MetricInterfaceRxBps = "interface_rx_bps"
	MetricInterfaceSpeed = "interface_speed_bps"
	MetricInterfaceOper  = "interface_oper_up"
)

// SeriesTarget identifies an snmp_exporter interface series after inventory join.
// Instance is the management IPv4 (Prometheus instance label). Device is the
// file_sd device=FQDN label. Prefer Instance when set; Device is a fallback.
type SeriesTarget struct {
	Instance string
	Device   string
	IfName   string
	IfDescr  string
	IfAlias  string
}

// Matcher builds a PromQL label matcher body (without braces) for an interface.
// Prefer instance+ifName; fall back to device+ifName. Never interpolates
// unchecked user PromQL — only escaped label values from inventory.
func Matcher(t SeriesTarget) (string, error) {
	iface := firstNonEmpty(t.IfName, t.IfDescr, t.IfAlias)
	if iface == "" {
		return "", fmt.Errorf("catalog: interface name is required")
	}
	parts := []string{`ifName=` + quoteLabel(iface)}
	switch {
	case t.Instance != "":
		parts = append([]string{`instance=` + quoteLabel(t.Instance)}, parts...)
	case t.Device != "":
		parts = append([]string{`device=` + quoteLabel(t.Device)}, parts...)
	default:
		return "", fmt.Errorf("catalog: instance or device label is required")
	}
	return strings.Join(parts, ","), nil
}

// InstantQuery returns a PromQL instant expression for a metric alias.
// Rate window defaults to 5m for counter rates.
func InstantQuery(metric string, t SeriesTarget, rateWindow string) (string, string, error) {
	metric = strings.TrimSpace(metric)
	if rateWindow == "" {
		rateWindow = "5m"
	}
	m, err := Matcher(t)
	if err != nil {
		return "", "", err
	}
	switch metric {
	case MetricInterfaceTxBps, "tx_bps", "ifHCOutOctets":
		return MetricInterfaceTxBps, fmt.Sprintf(`8 * rate(ifHCOutOctets{%s}[%s])`, m, rateWindow), nil
	case MetricInterfaceRxBps, "rx_bps", "ifHCInOctets":
		return MetricInterfaceRxBps, fmt.Sprintf(`8 * rate(ifHCInOctets{%s}[%s])`, m, rateWindow), nil
	case MetricInterfaceSpeed, "ifHighSpeed", "speed_bps":
		return MetricInterfaceSpeed, fmt.Sprintf(`ifHighSpeed{%s} * 1000000`, m), nil
	case MetricInterfaceOper, "ifOperStatus", "oper_up":
		// ifOperStatus 1 = up in IF-MIB.
		return MetricInterfaceOper, fmt.Sprintf(`(ifOperStatus{%s} == 1)`, m), nil
	default:
		return "", "", fmt.Errorf("catalog: unknown metric %q", metric)
	}
}

// UnitFor returns the unit string for a catalog metric.
func UnitFor(metric string) string {
	switch strings.TrimSpace(metric) {
	case MetricInterfaceTxBps, MetricInterfaceRxBps, MetricInterfaceSpeed,
		"tx_bps", "rx_bps", "ifHCOutOctets", "ifHCInOctets", "ifHighSpeed", "speed_bps":
		return "bps"
	case MetricInterfaceOper, "ifOperStatus", "oper_up":
		return "ratio"
	default:
		return ""
	}
}

func quoteLabel(v string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + replacer.Replace(v) + `"`
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
