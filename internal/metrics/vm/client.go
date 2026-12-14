// Package vm writes and queries VictoriaMetrics via Prometheus-compatible HTTP.
package vm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/metrics"
)

// Client talks to a VictoriaMetrics (or compatible) base URL.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// New returns a Client. baseURL is e.g. http://127.0.0.1:8428 (no trailing slash).
func New(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Configured reports whether a write/query base URL is set.
func (c *Client) Configured() bool {
	return c != nil && c.BaseURL != ""
}

// WriteImport posts samples in Prometheus exposition format to
// /api/v1/import/prometheus. Timestamps are milliseconds when set.
func (c *Client) WriteImport(ctx context.Context, samples []metrics.Sample) error {
	if !c.Configured() {
		return fmt.Errorf("vm: victoria metrics URL is not configured")
	}
	if len(samples) == 0 {
		return nil
	}
	body := formatPrometheus(samples)
	endpoint := c.BaseURL + "/api/v1/import/prometheus"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("vm: build import request: %w", err)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp, err := c.http().Do(req)
	if err != nil {
		return fmt.Errorf("vm: import request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("vm: import %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// QueryURL returns the Prometheus API query base (same host; PromQL client
// appends /api/v1/query). Empty when unconfigured.
func (c *Client) QueryURL() string {
	if !c.Configured() {
		return ""
	}
	return c.BaseURL
}

func (c *Client) http() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

func formatPrometheus(samples []metrics.Sample) []byte {
	var b strings.Builder
	for _, s := range samples {
		b.WriteString(s.Name)
		if len(s.Labels) > 0 {
			b.WriteByte('{')
			keys := make([]string, 0, len(s.Labels))
			for k := range s.Labels {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for i, k := range keys {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(k)
				b.WriteByte('=')
				b.WriteString(quoteLabel(s.Labels[k]))
			}
			b.WriteByte('}')
		}
		b.WriteByte(' ')
		b.WriteString(formatFloat(s.Value))
		if !s.Timestamp.IsZero() {
			b.WriteByte(' ')
			b.WriteString(fmt.Sprintf("%d", s.Timestamp.UTC().UnixMilli()))
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func quoteLabel(v string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + replacer.Replace(v) + `"`
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ImportURL is exported for tests.
func ImportURL(base string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.String() + "/api/v1/import/prometheus"
}
