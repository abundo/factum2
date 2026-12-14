// Package icingastatus is a read-only Icinga2 API client for host/check state.
// It does not publish configuration; internal/icinga remains the write path.
package icingastatus

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to the Icinga2 HTTP API with basic auth.
type Client struct {
	BaseURL    string
	Username   string
	Password   string
	HTTPClient *http.Client
}

// HostStatus is a normalized host check state for map nodes.
type HostStatus struct {
	Name            string
	State           int // 0 OK, 1 DOWN (Icinga host), 2 UNREACHABLE, 3 PENDING-ish
	StateText       string
	Acknowledgement int
	Address         string
	LastHardState   int
	LastHardChange  time.Time
	Output          string
}

// New builds a status client. Empty BaseURL means "not configured".
func New(baseURL, user, pass string) *Client {
	return &Client{
		BaseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Username: user,
		Password: pass,
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // matches existing Icinga sync client
			},
		},
	}
}

// Configured reports whether a URL is set.
func (c *Client) Configured() bool {
	return c != nil && c.BaseURL != ""
}

// HostsByNames fetches host objects whose names match any of names.
// When names is empty, returns an empty slice without calling the API.
func (c *Client) HostsByNames(ctx context.Context, names []string) ([]HostStatus, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("icingastatus: icinga API URL is not configured")
	}
	uniq := uniqueNonEmpty(names)
	if len(uniq) == 0 {
		return nil, nil
	}
	filter := hostNameFilter(uniq)
	body, err := c.postFilter(ctx, "/v1/objects/hosts", filter)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Results []hostResult `json:"results"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("icingastatus: decode hosts: %w", err)
	}
	out := make([]HostStatus, 0, len(raw.Results))
	for _, r := range raw.Results {
		out = append(out, r.toStatus())
	}
	return out, nil
}

func hostNameFilter(names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, fmt.Sprintf(`host.name==%s`, quoteIcinga(n)))
	}
	return strings.Join(parts, " || ")
}

func (c *Client) postFilter(ctx context.Context, path, filter string) ([]byte, error) {
	payload, err := json.Marshal(map[string]any{"filter": filter})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HTTP-Method-Override", "GET")
	req.SetBasicAuth(c.Username, c.Password)
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("icingastatus: request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("icingastatus: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("icingastatus: %s: %s", resp.Status, truncate(string(body), 256))
	}
	return body, nil
}

type hostResult struct {
	Name  string `json:"name"`
	Attrs struct {
		State                int     `json:"state"`
		Address              string  `json:"address"`
		LastHardState        int     `json:"last_hard_state"`
		LastHardStateChanged float64 `json:"last_hard_state_change"`
		Acknowledgement      int     `json:"acknowledgement"`
		LastCheckResult      struct {
			Output string `json:"output"`
		} `json:"last_check_result"`
	} `json:"attrs"`
}

func (r hostResult) toStatus() HostStatus {
	return HostStatus{
		Name:            r.Name,
		State:           r.Attrs.State,
		StateText:       hostStateText(r.Attrs.State),
		Acknowledgement: r.Attrs.Acknowledgement,
		Address:         r.Attrs.Address,
		LastHardState:   r.Attrs.LastHardState,
		LastHardChange:  time.Unix(int64(r.Attrs.LastHardStateChanged), 0).UTC(),
		Output:          r.Attrs.LastCheckResult.Output,
	}
}

func hostStateText(state int) string {
	switch state {
	case 0:
		return "ok"
	case 1:
		return "down"
	case 2:
		return "unreachable"
	default:
		return "unknown"
	}
}

func quoteIcinga(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + replacer.Replace(s) + `"`
}

func uniqueNonEmpty(in []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
