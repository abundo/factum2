// Package promql is a Prometheus HTTP API read client for weathermap queries.
// It is separate from internal/prometheus, which only writes snmp_exporter file_sd.
package promql

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client queries Prometheus (or any PromQL-compatible API) over HTTP.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	// BearerToken is optional; empty means no Authorization header.
	BearerToken string
}

// Sample is one instant vector point.
type Sample struct {
	Metric    map[string]string
	Value     float64
	Timestamp time.Time
}

// InstantResult is a successful instant query.
type InstantResult struct {
	Samples []Sample
}

// RangeSample is one matrix series.
type RangeSample struct {
	Metric map[string]string
	Values []SamplePoint
}

// SamplePoint is a single (time, value) pair in a range series.
type SamplePoint struct {
	Timestamp time.Time
	Value     float64
}

// RangeResult is a successful range query.
type RangeResult struct {
	Series []RangeSample
}

// New builds a client. baseURL is the Prometheus root (no trailing slash),
// e.g. http://127.0.0.1:9090. Empty baseURL is allowed; Query methods then
// return a configuration error without dialing.
func New(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

// QueryBaseFromReloadURL derives the Prometheus HTTP root from Settings'
// PrometheusReloadURL (typically http://host:9090/-/reload).
func QueryBaseFromReloadURL(reloadURL string) string {
	u := strings.TrimSpace(reloadURL)
	if u == "" {
		return ""
	}
	u = strings.TrimRight(u, "/")
	for _, suffix := range []string{"/-/reload", "/-/quit"} {
		if strings.HasSuffix(u, suffix) {
			return strings.TrimSuffix(u, suffix)
		}
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	parsed.Path = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/")
}

// Instant runs GET /api/v1/query.
func (c *Client) Instant(ctx context.Context, query string, at time.Time) (*InstantResult, error) {
	if c == nil || c.BaseURL == "" {
		return nil, fmt.Errorf("promql: prometheus query URL is not configured")
	}
	params := url.Values{}
	params.Set("query", query)
	if !at.IsZero() {
		params.Set("time", formatUnix(at))
	}
	body, err := c.get(ctx, "/api/v1/query", params)
	if err != nil {
		return nil, err
	}
	samples, err := parseVector(body)
	if err != nil {
		return nil, err
	}
	return &InstantResult{Samples: samples}, nil
}

// Range runs GET /api/v1/query_range.
func (c *Client) Range(ctx context.Context, query string, start, end time.Time, step time.Duration) (*RangeResult, error) {
	if c == nil || c.BaseURL == "" {
		return nil, fmt.Errorf("promql: prometheus query URL is not configured")
	}
	if step <= 0 {
		step = 15 * time.Second
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("start", formatUnix(start))
	params.Set("end", formatUnix(end))
	params.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
	body, err := c.get(ctx, "/api/v1/query_range", params)
	if err != nil {
		return nil, err
	}
	series, err := parseMatrix(body)
	if err != nil {
		return nil, err
	}
	return &RangeResult{Series: series}, nil
}

func (c *Client) get(ctx context.Context, path string, params url.Values) ([]byte, error) {
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	reqURL := c.BaseURL + path + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	if c.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.BearerToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("promql: request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("promql: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("promql: %s: %s", resp.Status, truncate(string(body), 256))
	}
	var envelope struct {
		Status    string          `json:"status"`
		Data      json.RawMessage `json:"data"`
		ErrorType string          `json:"errorType"`
		Error     string          `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("promql: decode response: %w", err)
	}
	if envelope.Status != "success" {
		msg := envelope.Error
		if msg == "" {
			msg = string(body)
		}
		return nil, fmt.Errorf("promql: query %s: %s", envelope.ErrorType, msg)
	}
	return envelope.Data, nil
}

func parseVector(data []byte) ([]Sample, error) {
	var payload struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("promql: decode vector: %w", err)
	}
	if payload.ResultType != "" && payload.ResultType != "vector" {
		return nil, fmt.Errorf("promql: expected vector, got %s", payload.ResultType)
	}
	out := make([]Sample, 0, len(payload.Result))
	for _, r := range payload.Result {
		ts, val, err := parsePair(r.Value)
		if err != nil {
			return nil, err
		}
		out = append(out, Sample{Metric: r.Metric, Timestamp: ts, Value: val})
	}
	return out, nil
}

func parseMatrix(data []byte) ([]RangeSample, error) {
	var payload struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Values [][]any           `json:"values"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("promql: decode matrix: %w", err)
	}
	if payload.ResultType != "" && payload.ResultType != "matrix" {
		return nil, fmt.Errorf("promql: expected matrix, got %s", payload.ResultType)
	}
	out := make([]RangeSample, 0, len(payload.Result))
	for _, r := range payload.Result {
		points := make([]SamplePoint, 0, len(r.Values))
		for _, pair := range r.Values {
			ts, val, err := parsePair(pair)
			if err != nil {
				return nil, err
			}
			points = append(points, SamplePoint{Timestamp: ts, Value: val})
		}
		out = append(out, RangeSample{Metric: r.Metric, Values: points})
	}
	return out, nil
}

func parsePair(pair []any) (time.Time, float64, error) {
	if len(pair) != 2 {
		return time.Time{}, 0, fmt.Errorf("promql: bad sample pair length %d", len(pair))
	}
	var unix float64
	switch t := pair[0].(type) {
	case float64:
		unix = t
	case json.Number:
		v, err := t.Float64()
		if err != nil {
			return time.Time{}, 0, err
		}
		unix = v
	default:
		return time.Time{}, 0, fmt.Errorf("promql: bad timestamp type %T", pair[0])
	}
	s, ok := pair[1].(string)
	if !ok {
		return time.Time{}, 0, fmt.Errorf("promql: bad value type %T", pair[1])
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("promql: parse value %q: %w", s, err)
	}
	sec := int64(unix)
	nsec := int64((unix - float64(sec)) * 1e9)
	return time.Unix(sec, nsec).UTC(), val, nil
}

func formatUnix(t time.Time) string {
	return strconv.FormatFloat(float64(t.UTC().UnixNano())/1e9, 'f', -1, 64)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
