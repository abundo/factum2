// Package selfserve exposes cheap process health and Prometheus-text
// self-metrics for factum2-monitor / factum2-collector (RFC M7).
package selfserve

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Snapshot is optional dynamic gauges gathered on each /metrics scrape.
type Snapshot func(ctx context.Context) []Sample

// Sample is one labeled gauge/counter for text exposition.
type Sample struct {
	Name   string
	Help   string
	Type   string // "gauge" or "counter"
	Labels map[string]string
	Value  float64
}

// Registry holds process counters and an optional Snapshot hook.
type Registry struct {
	mu        sync.Mutex
	counters  map[string]*atomic.Uint64
	gauges    map[string]*atomic.Uint64 // stored as float bits via math? keep simple uint for counts
	floatGauge map[string]float64
	snapshot  Snapshot
	ready     func(ctx context.Context) error
	component string
	version   string
	collector string
}

// New builds a Registry. component is "monitor" or "collector".
func New(component, version, collectorID string) *Registry {
	return &Registry{
		counters:   map[string]*atomic.Uint64{},
		gauges:     map[string]*atomic.Uint64{},
		floatGauge: map[string]float64{},
		component:  component,
		version:    version,
		collector:  collectorID,
	}
}

// SetSnapshot installs a callback invoked on each /metrics scrape.
func (r *Registry) SetSnapshot(fn Snapshot) { r.snapshot = fn }

// SetReady installs readiness (DB ping, flags, …). Nil means always ready.
func (r *Registry) SetReady(fn func(ctx context.Context) error) { r.ready = fn }

// Inc increments a named counter.
func (r *Registry) Inc(name string, delta uint64) {
	r.mu.Lock()
	c, ok := r.counters[name]
	if !ok {
		c = &atomic.Uint64{}
		r.counters[name] = c
	}
	r.mu.Unlock()
	c.Add(delta)
}

// SetGauge sets a float gauge.
func (r *Registry) SetGauge(name string, v float64) {
	r.mu.Lock()
	r.floatGauge[name] = v
	r.mu.Unlock()
}

// Handler returns an http.Handler with /health, /ready, /metrics.
func (r *Registry) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", r.handleHealth)
	mux.HandleFunc("GET /ready", r.handleReady)
	mux.HandleFunc("GET /metrics", r.handleMetrics)
	return mux
}

// ListenAndServe binds addr until ctx is cancelled.
func (r *Registry) ListenAndServe(ctx context.Context, addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("selfserve: listen %s: %w", addr, err)
	}
	srv := &http.Server{Handler: r.Handler(), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		<-errCh
		return ctx.Err()
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (r *Registry) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"component":   r.component,
		"version":     r.version,
		"collector_id": r.collector,
	})
}

func (r *Registry) handleReady(w http.ResponseWriter, req *http.Request) {
	if r.ready != nil {
		if err := r.ready(req.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"ok":    false,
				"error": err.Error(),
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (r *Registry) handleMetrics(w http.ResponseWriter, req *http.Request) {
	var b strings.Builder
	base := map[string]string{
		"component":    r.component,
		"collector_id": r.collector,
	}
	writeMetric(&b, "factum_monitor_up", "Process is up", "gauge", base, 1)
	writeMetric(&b, "factum_monitor_info", "Build identity (value always 1)", "gauge", mergeLabels(base, map[string]string{"version": r.version}), 1)

	r.mu.Lock()
	names := make([]string, 0, len(r.counters))
	for n := range r.counters {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		writeMetric(&b, n, n, "counter", base, float64(r.counters[n].Load()))
	}
	gnames := make([]string, 0, len(r.floatGauge))
	for n := range r.floatGauge {
		gnames = append(gnames, n)
	}
	sort.Strings(gnames)
	for _, n := range gnames {
		writeMetric(&b, n, n, "gauge", base, r.floatGauge[n])
	}
	snap := r.snapshot
	r.mu.Unlock()

	if snap != nil {
		for _, s := range snap(req.Context()) {
			labels := mergeLabels(base, s.Labels)
			typ := s.Type
			if typ == "" {
				typ = "gauge"
			}
			writeMetric(&b, s.Name, s.Help, typ, labels, s.Value)
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func writeMetric(b *strings.Builder, name, help, typ string, labels map[string]string, value float64) {
	if help != "" {
		fmt.Fprintf(b, "# HELP %s %s\n", name, help)
	}
	if typ != "" {
		fmt.Fprintf(b, "# TYPE %s %s\n", name, typ)
	}
	fmt.Fprintf(b, "%s%s %g\n", name, formatLabels(labels), value)
}

func formatLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		if k == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, k, escapeLabel(labels[k])))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

func mergeLabels(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
