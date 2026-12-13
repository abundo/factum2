package active

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"
)

// DNSConfig is JSON for check_type=dns.
type DNSConfig struct {
	Name          string   `json:"name"`
	Server        string   `json:"server"` // optional; empty = system resolver
	QType         string   `json:"qtype"`  // A (default), AAAA, CNAME, TXT
	ExpectRcode   string   `json:"expect_rcode"` // NOERROR (default) or empty = any success
	ExpectAnswers []string `json:"expect_answers"`
}

// LookupFn is injectable A/AAAA lookup (network is "ip4" or "ip6").
type LookupFn func(ctx context.Context, network, host string) ([]net.IP, error)

// RunDNS resolves name and validates rcode/answers.
// Uses Go's net.Resolver; "rcode" success is modeled as lookup OK vs error
// (NXDOMAIN/SERVFAIL → critical/unknown). Exact wire rcode needs miekg/dns;
// this lab path stays on stdlib.
func RunDNS(ctx context.Context, raw json.RawMessage, lookup LookupFn) Result {
	start := time.Now()
	var cfg DNSConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Result{State: StateUnknown, Message: "invalid dns config: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		return Result{State: StateUnknown, Message: "dns config requires name", ObservedAt: start.UTC(), ExitCode: 3}
	}
	qtype := strings.ToUpper(strings.TrimSpace(cfg.QType))
	if qtype == "" {
		qtype = "A"
	}
	expectRcode := strings.ToUpper(strings.TrimSpace(cfg.ExpectRcode))
	if expectRcode == "" {
		expectRcode = "NOERROR"
	}

	resolver := &net.Resolver{PreferGo: true}
	if strings.TrimSpace(cfg.Server) != "" {
		server := cfg.Server
		if _, _, err := net.SplitHostPort(server); err != nil {
			server = net.JoinHostPort(server, "53")
		}
		resolver.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, server)
		}
	}
	if lookup == nil {
		lookup = resolver.LookupIP
	}

	var answers []string
	var lookupErr error
	switch qtype {
	case "A", "AAAA":
		network := "ip4"
		if qtype == "AAAA" {
			network = "ip6"
		}
		addrs, err := lookup(ctx, network, name)
		lookupErr = err
		for _, a := range addrs {
			answers = append(answers, a.String())
		}
	case "CNAME":
		cname, err := resolver.LookupCNAME(ctx, name)
		lookupErr = err
		if cname != "" {
			answers = append(answers, strings.TrimSuffix(cname, "."))
		}
	case "TXT":
		txts, err := resolver.LookupTXT(ctx, name)
		lookupErr = err
		answers = append(answers, txts...)
	default:
		return Result{State: StateUnknown, Message: "unsupported qtype " + qtype, ObservedAt: time.Now().UTC(), ExitCode: 3}
	}

	dur := time.Since(start)
	now := time.Now().UTC()
	if lookupErr != nil {
		// Map common failures.
		msg := lookupErr.Error()
		state := StateCritical
		rcode := "SERVFAIL"
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "no such host") || strings.Contains(lower, "nxdomain") {
			rcode = "NXDOMAIN"
		}
		if ctx.Err() != nil {
			state = StateUnknown
			rcode = "UNKNOWN"
		}
		if expectRcode != "NOERROR" && strings.EqualFold(expectRcode, rcode) {
			return Result{
				State:      StateOK,
				Message:    fmt.Sprintf("DNS %s %s rcode=%s (expected)", name, qtype, rcode),
				Duration:   dur,
				ObservedAt: now,
				ExitCode:   0,
			}
		}
		return Result{
			State:      state,
			Message:    fmt.Sprintf("DNS %s %s: %s", name, qtype, msg),
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   exitForState(state),
		}
	}

	if expectRcode != "NOERROR" {
		return Result{
			State:      StateCritical,
			Message:    fmt.Sprintf("DNS %s %s got NOERROR, expected %s", name, qtype, expectRcode),
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   2,
		}
	}

	state := StateOK
	msg := fmt.Sprintf("DNS %s %s answers=%v", name, qtype, answers)
	if len(cfg.ExpectAnswers) > 0 {
		want := map[string]struct{}{}
		for _, a := range cfg.ExpectAnswers {
			want[strings.ToLower(strings.TrimSpace(a))] = struct{}{}
		}
		for _, a := range answers {
			delete(want, strings.ToLower(a))
		}
		if len(want) > 0 {
			state = StateCritical
			missing := make([]string, 0, len(want))
			for k := range want {
				missing = append(missing, k)
			}
			msg += fmt.Sprintf("; missing expected %v", missing)
		}
	}
	return Result{
		State:      state,
		Message:    msg,
		Duration:   dur,
		Perfdata:   fmt.Sprintf("time=%.6fs;;;0 answers=%d;;;0", dur.Seconds(), len(answers)),
		ObservedAt: now,
		ExitCode:   exitForState(state),
	}
}
