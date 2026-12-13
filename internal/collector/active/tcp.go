package active

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// TCPConfig is JSON for check_type=tcp.
type TCPConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// DialTCP is injectable for tests.
type DialTCP func(ctx context.Context, network, address string) (net.Conn, error)

// RunTCP connects to host:port within the context deadline.
func RunTCP(ctx context.Context, raw json.RawMessage, dial DialTCP) Result {
	start := time.Now()
	var cfg TCPConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Result{State: StateUnknown, Message: "invalid tcp config: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	if cfg.Host == "" || cfg.Port <= 0 || cfg.Port > 65535 {
		return Result{State: StateUnknown, Message: "tcp config requires host and port", ObservedAt: start.UTC(), ExitCode: 3}
	}
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", cfg.Port))
	conn, err := dial(ctx, "tcp", addr)
	dur := time.Since(start)
	now := time.Now().UTC()
	if err != nil {
		state := StateCritical
		if ctx.Err() != nil {
			state = StateUnknown
		}
		return Result{
			State:      state,
			Message:    fmt.Sprintf("TCP %s: %v", addr, err),
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   exitForState(state),
		}
	}
	_ = conn.Close()
	return Result{
		State:      StateOK,
		Message:    fmt.Sprintf("TCP %s open", addr),
		Duration:   dur,
		Perfdata:   fmt.Sprintf("time=%.6fs;;;0", dur.Seconds()),
		ObservedAt: now,
		ExitCode:   0,
	}
}

func exitForState(state string) int {
	switch state {
	case StateOK:
		return 0
	case StateWarning:
		return 1
	case StateCritical:
		return 2
	default:
		return 3
	}
}
