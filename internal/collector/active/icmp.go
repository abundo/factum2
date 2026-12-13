package active

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ICMPConfig is JSON for check_type=icmp.
type ICMPConfig struct {
	Host           string  `json:"host"`
	Count          int     `json:"count"`
	PacketLossWarn float64 `json:"packet_loss_warn"` // percent; default 20
	PacketLossCrit float64 `json:"packet_loss_crit"` // percent; default 50
	RTTWarnMs      float64 `json:"rtt_warn_ms"`
	RTTCritMs      float64 `json:"rtt_crit_ms"`
}

// PingFn runs a ping and returns loss percent and average RTT in ms.
// Injectable for tests (avoids CAP_NET_RAW in CI).
type PingFn func(ctx context.Context, host string, count int) (lossPct, rttMs float64, raw string, err error)

// DefaultPing runs /usr/bin/ping or /bin/ping with fixed argv (no shell).
func DefaultPing(ctx context.Context, host string, count int) (lossPct, rttMs float64, raw string, err error) {
	if count <= 0 {
		count = 3
	}
	bin := pingBinary()
	if bin == "" {
		return 0, 0, "", fmt.Errorf("ping binary not found")
	}
	// Fixed args only — host is a single argv element, never interpolated into a shell.
	cmd := exec.CommandContext(ctx, bin, "-c", strconv.Itoa(count), "-n", "-w", "10", host)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	raw = buf.String()
	lossPct, rttMs, parseErr := parsePingOutput(raw)
	if parseErr != nil && runErr != nil {
		return 0, 0, raw, fmt.Errorf("%w (%v)", runErr, parseErr)
	}
	if parseErr != nil {
		return 0, 0, raw, parseErr
	}
	// Non-zero exit with parsed loss is still usable (100% loss).
	return lossPct, rttMs, raw, nil
}

func pingBinary() string {
	for _, p := range []string{"/usr/bin/ping", "/bin/ping"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("ping"); err == nil {
		return p
	}
	return ""
}

func parsePingOutput(out string) (lossPct, rttMs float64, err error) {
	// Linux: "3 packets transmitted, 3 received, 0% packet loss, time 2003ms"
	// and "rtt min/avg/max/mdev = 0.045/0.067/0.089/0.018 ms"
	lossPct = -1
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "packet loss") {
			// find "N% packet loss"
			parts := strings.Split(line, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if strings.Contains(p, "packet loss") {
					f := strings.Fields(p)
					if len(f) > 0 {
						s := strings.TrimSuffix(f[0], "%")
						v, e := strconv.ParseFloat(s, 64)
						if e == nil {
							lossPct = v
						}
					}
				}
			}
		}
		if strings.HasPrefix(line, "rtt ") || strings.HasPrefix(line, "round-trip ") {
			// rtt min/avg/max/mdev = a/b/c/d ms
			eq := strings.Index(line, "=")
			if eq >= 0 {
				rest := strings.TrimSpace(line[eq+1:])
				rest = strings.TrimSuffix(rest, " ms")
				nums := strings.Split(rest, "/")
				if len(nums) >= 2 {
					if v, e := strconv.ParseFloat(nums[1], 64); e == nil {
						rttMs = v
					}
				}
			}
		}
	}
	if lossPct < 0 {
		return 0, 0, fmt.Errorf("could not parse ping loss from output")
	}
	return lossPct, rttMs, nil
}

// RunICMP measures reachability via PingFn (default: system ping).
func RunICMP(ctx context.Context, raw json.RawMessage, ping PingFn) Result {
	start := time.Now()
	var cfg ICMPConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Result{State: StateUnknown, Message: "invalid icmp config: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return Result{State: StateUnknown, Message: "icmp config requires host", ObservedAt: start.UTC(), ExitCode: 3}
	}
	count := cfg.Count
	if count <= 0 {
		count = 3
	}
	warnLoss := cfg.PacketLossWarn
	if warnLoss == 0 {
		warnLoss = 20
	}
	critLoss := cfg.PacketLossCrit
	if critLoss == 0 {
		critLoss = 50
	}
	if ping == nil {
		ping = DefaultPing
	}

	loss, rtt, _, err := ping(ctx, host, count)
	dur := time.Since(start)
	now := time.Now().UTC()
	if err != nil {
		state := StateUnknown
		if ctx.Err() != nil {
			state = StateUnknown
		} else {
			state = StateCritical
		}
		return Result{
			State:      state,
			Message:    fmt.Sprintf("ICMP %s: %v", host, err),
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   exitForState(state),
		}
	}

	state := StateOK
	msg := fmt.Sprintf("ICMP %s loss=%.1f%% rtt=%.3fms", host, loss, rtt)
	if loss >= critLoss {
		state = StateCritical
	} else if loss >= warnLoss {
		state = StateWarning
	}
	if state == StateOK || state == StateWarning {
		if cfg.RTTCritMs > 0 && rtt >= cfg.RTTCritMs {
			state = StateCritical
			msg += " (rtt critical)"
		} else if cfg.RTTWarnMs > 0 && rtt >= cfg.RTTWarnMs {
			if state == StateOK {
				state = StateWarning
			}
			msg += " (rtt warning)"
		}
	}
	return Result{
		State:      state,
		Message:    msg,
		Duration:   dur,
		Perfdata:   fmt.Sprintf("loss=%.1f%%;;;0;100 rtt=%.3fms;;;0", loss, rtt),
		ObservedAt: now,
		ExitCode:   exitForState(state),
	}
}
