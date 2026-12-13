// Package active implements ICMP, TCP, HTTP/TLS, DNS, and Nagios-compatible
// plugin active checks for the native collector plane (RFC M4).
package active

import (
	"strings"
	"time"
)

// Nagios-compatible exit / hard-state names.
const (
	StateOK       = "ok"
	StateWarning  = "warning"
	StateCritical = "critical"
	StateUnknown  = "unknown"
	StateStale    = "stale"
)

// Check type identifiers stored on monitor_checks.check_type.
const (
	TypeICMP   = "icmp"
	TypeTCP    = "tcp"
	TypeHTTP   = "http"
	TypeDNS    = "dns"
	TypePlugin = "plugin"
)

// ActiveTypes are check types executed by the active runner (not SNMP).
var ActiveTypes = []string{TypeICMP, TypeTCP, TypeHTTP, TypeDNS, TypePlugin}

// IsActiveType reports whether checkType is an M4 active check.
func IsActiveType(checkType string) bool {
	switch checkType {
	case TypeICMP, TypeTCP, TypeHTTP, TypeDNS, TypePlugin:
		return true
	default:
		return false
	}
}

// Result is one observation from an active check.
type Result struct {
	State      string
	Message    string
	Duration   time.Duration
	Perfdata   string
	ExitCode   int // Nagios exit; -1 when not from a plugin
	ObservedAt time.Time
}

// StateFromExit maps Nagios plugin exit codes to states.
// Timeout/crash callers should pass code 3 (UNKNOWN) or set State directly.
func StateFromExit(code int) string {
	switch code {
	case 0:
		return StateOK
	case 1:
		return StateWarning
	case 2:
		return StateCritical
	default:
		return StateUnknown
	}
}

// SplitPerfdata splits Nagios plugin output into message and perfdata
// (text after the first unescaped '|').
func SplitPerfdata(out string) (msg, perf string) {
	out = strings.TrimSpace(out)
	if out == "" {
		return "", ""
	}
	i := strings.IndexByte(out, '|')
	if i < 0 {
		return out, ""
	}
	return strings.TrimSpace(out[:i]), strings.TrimSpace(out[i+1:])
}
