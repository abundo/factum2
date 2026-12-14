package selfserve

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthReadyMetrics(t *testing.T) {
	r := New("monitor", "1.2.3", "local")
	r.Inc("factum_monitor_poll_errors_total", 2)
	r.SetGauge("factum_monitor_queue_size", 7)
	r.SetSnapshot(func(ctx context.Context) []Sample {
		return []Sample{{
			Name:  "factum_monitor_stale_checks",
			Help:  "Stale check states",
			Type:  "gauge",
			Value: 3,
		}}
	})
	r.SetReady(func(ctx context.Context) error { return nil })

	srv := httptest.NewServer(r.Handler())
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("health %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ready %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	text := string(body)
	for _, want := range []string{
		"factum_monitor_up",
		`version="1.2.3"`,
		"factum_monitor_poll_errors_total",
		"factum_monitor_queue_size",
		"factum_monitor_stale_checks",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("metrics missing %q:\n%s", want, text)
		}
	}
}

func TestReadyFails(t *testing.T) {
	r := New("collector", "dev", "site-a")
	r.SetReady(func(ctx context.Context) error {
		return context.DeadlineExceeded
	})
	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code %d", rec.Code)
	}
}
