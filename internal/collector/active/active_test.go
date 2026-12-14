package active

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStateFromExit(t *testing.T) {
	if StateFromExit(0) != StateOK || StateFromExit(1) != StateWarning || StateFromExit(2) != StateCritical || StateFromExit(99) != StateUnknown {
		t.Fatal("exit mapping")
	}
}

func TestSplitPerfdata(t *testing.T) {
	msg, perf := SplitPerfdata("OK everything | time=1s;;;0")
	if msg != "OK everything" || perf != "time=1s;;;0" {
		t.Fatalf("%q %q", msg, perf)
	}
}

func TestRunTCPOK(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_ = c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	cfg, _ := json.Marshal(map[string]any{"host": "127.0.0.1", "port": mustAtoi(port)})
	res := RunTCP(context.Background(), cfg, nil)
	if res.State != StateOK {
		t.Fatalf("%+v", res)
	}
}

func TestRunTCPTimeoutUnknown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	cfg, _ := json.Marshal(map[string]any{"host": "127.0.0.1", "port": 9})
	res := RunTCP(ctx, cfg, dial)
	if res.State != StateUnknown {
		t.Fatalf("want unknown on timeout, got %+v", res)
	}
}

func TestRunHTTPOKAndBody(t *testing.T) {
	do := func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader("hello factum")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}
	cfg, _ := json.Marshal(map[string]any{
		"url": "https://example.invalid/health",
		"expect_status": []int{200},
		"expect_body_contains": "factum",
	})
	res := RunHTTP(context.Background(), cfg, do)
	if res.State != StateOK {
		t.Fatalf("%+v", res)
	}
}

func TestRunHTTPBadStatus(t *testing.T) {
	do := func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 503,
			Body:       io.NopCloser(strings.NewReader("no")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}
	cfg, _ := json.Marshal(map[string]any{"url": "https://example.invalid/", "expect_status": []int{200}})
	res := RunHTTP(context.Background(), cfg, do)
	if res.State != StateCritical {
		t.Fatalf("%+v", res)
	}
}

func TestRunDNSAnswers(t *testing.T) {
	lookup := func(ctx context.Context, network, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.2.3.4")}, nil
	}
	cfg, _ := json.Marshal(map[string]any{
		"name": "example.com",
		"qtype": "A",
		"expect_answers": []string{"1.2.3.4"},
	})
	res := RunDNS(context.Background(), cfg, lookup)
	if res.State != StateOK {
		t.Fatalf("%+v", res)
	}
}

func TestRunDNSMissingAnswer(t *testing.T) {
	lookup := func(ctx context.Context, network, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("9.9.9.9")}, nil
	}
	cfg, _ := json.Marshal(map[string]any{
		"name": "example.com",
		"expect_answers": []string{"1.2.3.4"},
	})
	res := RunDNS(context.Background(), cfg, lookup)
	if res.State != StateCritical {
		t.Fatalf("%+v", res)
	}
}

func TestRunICMPThresholds(t *testing.T) {
	ping := func(ctx context.Context, host string, count int) (float64, float64, string, error) {
		return 25, 12.5, "ok", nil
	}
	cfg, _ := json.Marshal(map[string]any{"host": "1.2.3.4", "packet_loss_warn": 20, "packet_loss_crit": 50})
	res := RunICMP(context.Background(), cfg, ping)
	if res.State != StateWarning {
		t.Fatalf("%+v", res)
	}
}

func TestParsePingOutput(t *testing.T) {
	out := `PING 127.0.0.1 (127.0.0.1) 56(84) bytes of data.
3 packets transmitted, 3 received, 0% packet loss, time 2002ms
rtt min/avg/max/mdev = 0.040/0.055/0.070/0.012 ms
`
	loss, rtt, err := parsePingOutput(out)
	if err != nil || loss != 0 || rtt < 0.05 || rtt > 0.06 {
		t.Fatalf("loss=%v rtt=%v err=%v", loss, rtt, err)
	}
}

func TestPluginAllowlist(t *testing.T) {
	a := ParseAllowlist("/usr/lib/nagios/plugins:/opt/checks")
	if err := a.Allowed("/usr/lib/nagios/plugins/check_http"); err != nil {
		t.Fatal(err)
	}
	if err := a.Allowed("/tmp/evil"); err == nil {
		t.Fatal("expected deny")
	}
	if err := a.Allowed("check_http"); err == nil {
		t.Fatal("relative denied")
	}
}

func TestRunPluginTimeoutUnknown(t *testing.T) {
	a := ParseAllowlist("/tmp")
	// Create a fake path that passes allowlist; runner won't Stat if we inject.
	// Use RunPlugin with injected runner and skip Stat by pointing at an existing dir file.
	// Instead call the runner path via a thin wrapper: test PluginRunner timeout directly
	// through Run with TypePlugin after creating a temp file.
	dir := t.TempDir()
	path := dir + "/check_ok"
	if err := writeExec(path, "#!/bin/sh\necho OK\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	a = ParseAllowlist(dir)
	run := func(ctx context.Context, path string, args []string) (int, string, string, error) {
		<-ctx.Done()
		return 3, "", "", ctx.Err()
	}
	cfg, _ := json.Marshal(map[string]any{"path": path, "args": []string{}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	res := RunPlugin(ctx, cfg, a, run)
	if res.State != StateUnknown {
		t.Fatalf("%+v", res)
	}
}

func TestRunPluginExitCodes(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/check_warn"
	if err := writeExec(path, "#!/bin/sh\necho 'WARN bag | load=1' \nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	a := ParseAllowlist(dir)
	cfg, _ := json.Marshal(map[string]any{"path": path})
	res := RunPlugin(context.Background(), cfg, a, nil)
	if res.State != StateWarning {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(res.Message, "WARN") || res.Perfdata == "" {
		t.Fatalf("perfdata/message %+v", res)
	}
}

func TestRunPluginCrashUnknown(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/check_crash"
	if err := writeExec(path, "#!/bin/sh\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	a := ParseAllowlist(dir)
	run := func(ctx context.Context, path string, args []string) (int, string, string, error) {
		return 3, "", "segfault", errors.New("signal: killed")
	}
	cfg, _ := json.Marshal(map[string]any{"path": path})
	res := RunPlugin(context.Background(), cfg, a, run)
	if res.State != StateUnknown {
		t.Fatalf("%+v", res)
	}
}

func TestNoShellInterpolation(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/check_args"
	if err := writeExec(path, "#!/bin/sh\nprintf '%s\\n' \"$1\"\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	a := ParseAllowlist(dir)
	// Metacharacters must be a single argv, not evaluated by a shell.
	cfg, _ := json.Marshal(map[string]any{"path": path, "args": []string{"$(reboot); echo pwned"}})
	res := RunPlugin(context.Background(), cfg, a, nil)
	if res.State != StateOK {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Message, "pwned") && !strings.Contains(res.Message, "$(reboot)") {
		t.Fatalf("shell appears to have expanded args: %q", res.Message)
	}
	if res.Message != "$(reboot); echo pwned" {
		t.Fatalf("expected literal argv in output, got %q", res.Message)
	}
}

func mustAtoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func writeExec(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o755)
}
