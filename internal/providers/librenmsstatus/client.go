// Package librenmsstatus is an optional LibreNMS REST read client for device
// IDs/status. It does not query numeric graphs; weathermap rates stay on Prometheus.
package librenmsstatus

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

// Client talks to LibreNMS /api/v0 with an API token.
type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

// DeviceStatus is a minimal LibreNMS device status view.
type DeviceStatus struct {
	DeviceID uint
	Hostname string
	Status   int // 1 up, 0 down (LibreNMS convention)
	StatusText string
}

// New builds a client. Empty BaseURL or Token means not configured.
func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:   strings.TrimSpace(token),
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // matches existing LibreNMS client
			},
		},
	}
}

// Configured reports whether URL and token are set.
func (c *Client) Configured() bool {
	return c != nil && c.BaseURL != "" && c.Token != ""
}

// DeviceByID GETs /api/v0/devices/:id. Missing devices return (nil, nil).
func (c *Client) DeviceByID(ctx context.Context, id uint) (*DeviceStatus, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("librenmsstatus: libreNMS API is not configured")
	}
	if id == 0 {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/api/v0/devices/%d", c.BaseURL, id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Auth-Token", c.Token)
	req.Header.Set("Accept", "application/json")
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("librenmsstatus: request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("librenmsstatus: read body: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("librenmsstatus: %s: %s", resp.Status, truncate(string(body), 256))
	}
	var payload struct {
		Devices []struct {
			DeviceID uint   `json:"device_id"`
			Hostname string `json:"hostname"`
			Status   int    `json:"status"`
		} `json:"devices"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("librenmsstatus: decode: %w", err)
	}
	if len(payload.Devices) == 0 {
		return nil, nil
	}
	d := payload.Devices[0]
	text := "down"
	if d.Status == 1 {
		text = "up"
	}
	return &DeviceStatus{
		DeviceID:   d.DeviceID,
		Hostname:   d.Hostname,
		Status:     d.Status,
		StatusText: text,
	}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
