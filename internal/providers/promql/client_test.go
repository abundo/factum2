package promql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQueryBaseFromReloadURL(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"http://127.0.0.1:9090/-/reload", "http://127.0.0.1:9090"},
		{"http://prom.example/-/reload/", "http://prom.example"},
		{"https://prom.example:9090/-/quit", "https://prom.example:9090"},
		{"http://127.0.0.1:9090/api/v1/query", "http://127.0.0.1:9090"},
		{"not-a-url", ""},
	}
	for _, tc := range cases {
		if got := QueryBaseFromReloadURL(tc.in); got != tc.want {
			t.Fatalf("QueryBaseFromReloadURL(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestInstantVector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Fatalf("path %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("query"); !strings.Contains(got, "ifHCOutOctets") {
			t.Fatalf("query %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status":"success",
			"data":{
				"resultType":"vector",
				"result":[{
					"metric":{"instance":"10.0.0.1","ifName":"Ethernet1"},
					"value":[1700000000.5,"1234.5"]
				}]
			}
		}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	res, err := c.Instant(context.Background(), `8*rate(ifHCOutOctets{instance="10.0.0.1"}[5m])`, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Samples) != 1 || res.Samples[0].Value != 1234.5 {
		t.Fatalf("%+v", res.Samples)
	}
	if res.Samples[0].Metric["ifName"] != "Ethernet1" {
		t.Fatalf("metric %+v", res.Samples[0].Metric)
	}
}

func TestInstantProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer srv.Close()
	c := New(srv.URL)
	_, err := c.Instant(context.Background(), "up", time.Time{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestInstantUnconfigured(t *testing.T) {
	c := New("")
	_, err := c.Instant(context.Background(), "up", time.Time{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRangeMatrix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" {
			t.Fatalf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status":"success",
			"data":{
				"resultType":"matrix",
				"result":[{
					"metric":{"instance":"10.0.0.1"},
					"values":[[1700000000,"1"],[1700000015,"2"]]
				}]
			}
		}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	end := time.Unix(1700000015, 0).UTC()
	start := end.Add(-30 * time.Second)
	res, err := c.Range(context.Background(), "up", start, end, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 1 || len(res.Series[0].Values) != 2 {
		t.Fatalf("%+v", res.Series)
	}
	if res.Series[0].Values[1].Value != 2 {
		t.Fatalf("%+v", res.Series[0].Values)
	}
}
