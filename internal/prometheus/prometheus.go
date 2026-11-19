package prometheus

//
// Write a Prometheus file_sd JSON of SNMP targets for snmp_exporter, and
// optionally ask Prometheus to reload.
//
// The scrape job itself is operator-owned. A typical companion config:
//
//	scrape_configs:
//	  - job_name: snmp
//	    metrics_path: /snmp
//	    file_sd_configs:
//	      - files: [/etc/prometheus/snmp_targets.json]
//	    relabel_configs:
//	      - source_labels: [__address__]
//	        target_label: __param_target
//	      - source_labels: [__param_target]
//	        target_label: instance
//	      - source_labels: [module]
//	        target_label: __param_module
//	      - source_labels: [auth]
//	        target_label: __param_auth
//	      - target_label: __address__
//	        replacement: 127.0.0.1:9116  # snmp_exporter
//

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

// renameFile is os.Rename; tests stub it to simulate a bind-mounted dest
// (EBUSY) so installConfFile's copy-in-place fallback is covered.
var renameFile = os.Rename

const (
	defaultModule = "if_mib"
	defaultAuth   = "public_v2"
)

// fileSDTarget is one Prometheus file_sd group. Targets is the device
// primary IPv4, which snmp_exporter dials directly, so a scrape does not
// need DNS. The device label is the display name: the Factum name with
// Settings.DefaultDomain appended when the name is not already qualified.
// Grafana splits Devices vs Virtual Machines on the optional vm=true label.
// The companion relabel copies the IP into instance, so series stay on the
// address while device is only the name shown in Grafana and alerts.
type fileSDTarget struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels,omitempty"`
}

type prometheusClient struct {
	c util.ConfigPrometheus
	// reload, if set, replaces httpReload - tests stub it so Sync doesn't
	// need a real Prometheus.
	reload func() error
}

func NewPrometheusClient(c util.ConfigPrometheus) *prometheusClient {
	return &prometheusClient{c: c}
}

func (p *prometheusClient) module() string {
	if strings.TrimSpace(p.c.Module) == "" {
		return defaultModule
	}
	return strings.TrimSpace(p.c.Module)
}

func (p *prometheusClient) auth() string {
	if strings.TrimSpace(p.c.Auth) == "" {
		return defaultAuth
	}
	return strings.TrimSpace(p.c.Auth)
}

func primaryIP(device *models.Device) string {
	return strings.Split(device.PrimaryIPv4, "/")[0]
}

func fileSDLabels(device *models.Device, module, auth, defaultDomain string) map[string]string {
	labels := map[string]string{
		"module": module,
		"auth":   auth,
		"device": util.FormatName(defaultDomain, device.Name),
	}
	if device.Site != "" {
		labels["site"] = device.Site
	}
	if device.Role != "" {
		labels["role"] = device.Role
	}
	if device.Manufacturer != "" {
		labels["manufacturer"] = device.Manufacturer
	}
	if device.ModelName != "" {
		labels["model"] = device.ModelName
	}
	if device.Platform != "" {
		labels["platform"] = device.Platform
	}
	if device.VM {
		labels["vm"] = "true"
	}
	return labels
}

// SaveTargets writes Prometheus file_sd JSON for devices to filename.
// Devices are sorted by name so successive writes stay byte-identical
// when the set hasn't changed. Returns the number of targets written.
func (p *prometheusClient) SaveTargets(filename string, devices []*models.Device) (int, error) {
	sorted := append([]*models.Device(nil), devices...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		return sorted[i].ID < sorted[j].ID
	})

	module := p.module()
	fallback := p.auth()
	targets := make([]fileSDTarget, 0, len(sorted))
	for _, device := range sorted {
		addr := primaryIP(device)
		if addr == "" {
			continue
		}
		targets = append(targets, fileSDTarget{
			Targets: []string{addr},
			Labels:  fileSDLabels(device, module, targetAuth(fallback, device.SNMPCommunity), p.c.DefaultDomain),
		})
	}

	body, err := json.MarshalIndent(targets, "", "  ")
	if err != nil {
		return 0, err
	}
	body = append(body, '\n')
	if err := os.WriteFile(filename, body, 0o644); err != nil {
		return 0, err
	}
	return len(targets), nil
}

// targetAuth is the snmp_exporter auth name for one device. An empty
// NetBox community keeps fallback (public_v2 unless Settings names
// another). A community becomes a stable name that is not the community
// string, so the secret is not stored as a Prometheus label.
func targetAuth(fallback, community string) string {
	if name := communityAuth(community); name != "" {
		return name
	}
	return fallback
}

// communityAuth is empty when community is empty. The same community
// always maps to the same name.
func communityAuth(community string) string {
	community = strings.TrimSpace(community)
	if community == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(community))
	return "c_" + hex.EncodeToString(sum[:6])
}

// SaveAuths writes an snmp_exporter auths file with one entry per distinct
// non-empty device community. The image's public_v2 is not redefined.
// Devices that share a community share an auth name.
func (p *prometheusClient) SaveAuths(filename string, devices []*models.Device) error {
	byName := map[string]string{}
	for _, device := range devices {
		if device == nil {
			continue
		}
		name := communityAuth(device.SNMPCommunity)
		if name == "" {
			continue
		}
		byName[name] = strings.TrimSpace(device.SNMPCommunity)
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("# Generated by factum2-prometheus from NetBox snmp.community_ro.\n")
	b.WriteString("# One auth per distinct community. Restart snmp_exporter after this file changes.\n")
	if len(names) == 0 {
		b.WriteString("auths: {}\n")
	} else {
		b.WriteString("auths:\n")
		for _, name := range names {
			fmt.Fprintf(&b, "  %s:\n    community: %s\n    security_level: noAuthNoPriv\n    version: 2\n", name, yamlDouble(byName[name]))
		}
	}
	return os.WriteFile(filename, []byte(b.String()), 0o644)
}

// yamlDouble quotes a community for a double-quoted YAML scalar.
func yamlDouble(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Reload POSTs PrometheusReloadURL (typically /-/reload). No-op when the
// URL is empty - file_sd re-reads DestFile on its own interval.
func (p *prometheusClient) Reload() error {
	if p.reload != nil {
		return p.reload()
	}
	return p.httpReload()
}

func (p *prometheusClient) httpReload() error {
	url := strings.TrimSpace(p.c.ReloadURL)
	if url == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("prometheus reload %s: %s", url, resp.Status)
	}
	return nil
}

// installConfFile installs tmpFile as dst, but only if its content differs
// from what's already there - this is what tells Sync() whether Prometheus
// actually needs a reload.
//
// Rename is preferred (atomic). A bind-mounted dest file (Docker/Podman
// volume of a single file) rejects rename with EBUSY; fall back to writing
// dst in place and removing the tmp file.
func installConfFile(tmpFile, dst string) (bool, error) {
	newContent, err := os.ReadFile(tmpFile)
	if err != nil {
		return false, err
	}
	oldContent, err := os.ReadFile(dst)
	if err == nil && bytes.Equal(oldContent, newContent) {
		os.Remove(tmpFile)
		return false, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if err := renameFile(tmpFile, dst); err != nil {
		if werr := os.WriteFile(dst, newContent, 0o644); werr != nil {
			os.Remove(tmpFile)
			return false, fmt.Errorf("rename %s %s: %v (write: %w)", tmpFile, dst, err, werr)
		}
		os.Remove(tmpFile)
	}
	return true, nil
}
