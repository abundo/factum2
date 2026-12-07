package peering

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestDialRefusesPrivateAndUnknown(t *testing.T) {
	ctx := context.Background()
	blocked := []string{
		"127.0.0.1",
		"10.1.2.3",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"::1",
		"fe80::1",
		"fc00::1",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if !ipBlocked(ip) {
			t.Fatalf("%s should be refused", raw)
		}
		lookup := func(context.Context, string) ([]net.IP, error) {
			return []net.IP{ip}, nil
		}
		_, err := dialPublic(ctx, "tcp", "whois.radb.net:43", lookup, nil)
		if !errors.Is(err, ErrPrivateAddress) {
			t.Fatalf("%s err = %v", raw, err)
		}
	}
	_, err := dialPublic(ctx, "tcp", "evil.example:43", nil, nil)
	if !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("unknown host err = %v", err)
	}
	if _, err := hostForKind("custom"); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("unknown kind err = %v", err)
	}
	if host, err := hostForKind("ripe"); err != nil || host != "rest.db.ripe.net" {
		t.Fatalf("ripe host = %q err=%v", host, err)
	}

	var dialed string
	lookup := func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.0.2.1")}, nil
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = addr
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	conn, err := dialPublic(ctx, "tcp", "whois.radb.net:43", lookup, dial)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if dialed != "192.0.2.1:43" {
		t.Fatalf("dialed %s", dialed)
	}
}

func TestRedirectRefused(t *testing.T) {
	err := safeHTTPClient().CheckRedirect(nil, nil)
	if !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("redirect err = %v", err)
	}
}
