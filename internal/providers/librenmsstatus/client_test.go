package librenmsstatus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeviceByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v0/devices/42" {
			t.Fatalf("path %s", r.URL.Path)
		}
		if r.Header.Get("X-Auth-Token") != "tok" {
			t.Fatalf("token %q", r.Header.Get("X-Auth-Token"))
		}
		_, _ = w.Write([]byte(`{"status":"ok","devices":[{"device_id":42,"hostname":"sw1","status":1}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	got, err := c.DeviceByID(context.Background(), 42)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.StatusText != "up" || got.Hostname != "sw1" {
		t.Fatalf("%+v", got)
	}
}

func TestDeviceByIDMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	got, err := c.DeviceByID(context.Background(), 9)
	if err != nil || got != nil {
		t.Fatalf("%v %+v", err, got)
	}
}
