package active

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxHTTPBody = 64 * 1024

// HTTPConfig is JSON for check_type=http.
type HTTPConfig struct {
	URL                 string   `json:"url"`
	Method              string   `json:"method"`
	ExpectStatus        []int    `json:"expect_status"`
	TLSVerify           *bool    `json:"tls_verify"` // nil/true = verify; false = skip
	ExpectBodyContains  string   `json:"expect_body_contains"`
	Headers             map[string]string `json:"headers"`
}

// HTTPDo is injectable for tests.
type HTTPDo func(req *http.Request) (*http.Response, error)

// RunHTTP performs an HTTP(S) request with configurable validation.
func RunHTTP(ctx context.Context, raw json.RawMessage, do HTTPDo) Result {
	start := time.Now()
	var cfg HTTPConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Result{State: StateUnknown, Message: "invalid http config: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return Result{State: StateUnknown, Message: "http config requires url", ObservedAt: start.UTC(), ExitCode: 3}
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodGet
	}
	expect := cfg.ExpectStatus
	if len(expect) == 0 {
		expect = []int{200}
	}
	tlsVerify := true
	if cfg.TLSVerify != nil {
		tlsVerify = *cfg.TLSVerify
	}

	req, err := http.NewRequestWithContext(ctx, method, cfg.URL, nil)
	if err != nil {
		return Result{State: StateUnknown, Message: err.Error(), ObservedAt: time.Now().UTC(), ExitCode: 3}
	}
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}

	if do == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: !tlsVerify} //nolint:gosec // lab-configurable
		client := &http.Client{Transport: tr}
		// Honour ctx deadline only; do not add a second timeout.
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		}
		do = client.Do
	}

	resp, err := do(req)
	dur := time.Since(start)
	now := time.Now().UTC()
	if err != nil {
		state := StateCritical
		if ctx.Err() != nil {
			state = StateUnknown
		}
		return Result{
			State:      state,
			Message:    fmt.Sprintf("HTTP %s: %v", cfg.URL, err),
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   exitForState(state),
		}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBody+1))
	truncated := false
	if len(body) > maxHTTPBody {
		body = body[:maxHTTPBody]
		truncated = true
	}

	okStatus := false
	for _, s := range expect {
		if resp.StatusCode == s {
			okStatus = true
			break
		}
	}
	msg := fmt.Sprintf("HTTP %s %d", method, resp.StatusCode)
	if truncated {
		msg += " (body truncated)"
	}
	state := StateOK
	if !okStatus {
		state = StateCritical
		msg += fmt.Sprintf("; expected %v", expect)
	}
	if cfg.ExpectBodyContains != "" && !strings.Contains(string(body), cfg.ExpectBodyContains) {
		state = StateCritical
		msg += "; body missing expected text"
	}
	return Result{
		State:      state,
		Message:    msg,
		Duration:   dur,
		Perfdata:   fmt.Sprintf("time=%.6fs;;;0 size=%dB;;;0", dur.Seconds(), len(body)),
		ObservedAt: now,
		ExitCode:   exitForState(state),
	}
}
