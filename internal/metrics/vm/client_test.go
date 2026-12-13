package vm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/metrics"
)

func TestWriteImport(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/import/prometheus" {
			t.Fatalf("path %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.WriteImport(context.Background(), []metrics.Sample{{
		Name:   metrics.MetricTransmitBytesTotal,
		Labels: map[string]string{"resource_id": "42", "device_id": "7"},
		Value:  99,
		Timestamp: time.Unix(1700000000, 0).UTC(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `factum_interface_transmit_bytes_total{device_id="7",resource_id="42"} 99 1700000000000`) {
		t.Fatalf("body %q", got)
	}
}

func TestWriteImportRequiresURL(t *testing.T) {
	c := New("")
	if err := c.WriteImport(context.Background(), []metrics.Sample{{Name: "x", Value: 1}}); err == nil {
		t.Fatal("expected error")
	}
}
