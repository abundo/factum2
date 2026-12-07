package peering

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// Compiled hosts. Kind selects the host. A database row never supplies a URL.
var sourceHost = map[string]string{
	"ripe":    "rest.db.ripe.net",
	"radb":    "whois.radb.net",
	"apnic":   "whois.apnic.net",
	"arin":    "whois.arin.net",
	"afrinic": "whois.afrinic.net",
	"lacnic":  "whois.lacnic.net",
}

// ErrPrivateAddress is returned when a resolved address is loopback,
// private, link-local, or otherwise not a public IRR address.
var ErrPrivateAddress = errors.New("refused non-public address")

// ErrRedirectRefused is returned when an IRR HTTP response redirects.
var ErrRedirectRefused = errors.New("redirect refused")

// ErrUnknownSource is returned when kind is not one of the compiled hosts.
var ErrUnknownSource = errors.New("unknown irr source")

func hostForKind(kind string) (string, error) {
	host, ok := sourceHost[kind]
	if !ok || host == "" {
		return "", ErrUnknownSource
	}
	return host, nil
}

func ipBlocked(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	// Shared address space (CGNAT), not covered by net.IP.IsPrivate.
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1]&0xc0 == 64 {
		return true
	}
	return false
}

// dialPublic looks up host and refuses any answer that is not a public address.
// lookup and dial are replaceable in tests. A nil lookup uses the default resolver.
func dialPublic(ctx context.Context, network, addr string, lookup func(context.Context, string) ([]net.IP, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if !compiledHost(host) {
		return nil, fmt.Errorf("%w: %s", ErrUnknownSource, host)
	}
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no addresses for %s", host)
	}
	for _, ip := range ips {
		if ipBlocked(ip) {
			return nil, fmt.Errorf("%w: %s", ErrPrivateAddress, ip)
		}
	}
	if dial == nil {
		dial = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	}
	return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
}

func compiledHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	switch host {
	case "www.peeringdb.com", "stat.ripe.net":
		return true
	}
	for _, compiled := range sourceHost {
		if host == compiled {
			return true
		}
	}
	return false
}

func safeHTTPClient() *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialPublic(ctx, network, addr, nil, nil)
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirectRefused
		},
	}
}
