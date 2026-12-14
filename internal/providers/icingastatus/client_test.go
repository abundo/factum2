package icingastatus

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostsByNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/objects/hosts" {
			t.Fatalf("path %s", r.URL.Path)
		}
		if r.Header.Get("X-HTTP-Method-Override") != "GET" {
			t.Fatal("missing method override")
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "icinga" || pass != "secret" {
			t.Fatalf("auth %v %q %q", ok, user, pass)
		}
		buf, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(buf), "sw1.example.com") || !strings.Contains(string(buf), "host.name==") {
			http.Error(w, "bad filter", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results":[{
				"name":"sw1.example.com",
				"attrs":{
					"state":0,
					"address":"10.0.0.1",
					"last_hard_state":0,
					"last_hard_state_change":1700000000,
					"acknowledgement":0,
					"last_check_result":{"output":"OK"}
				}
			}]
		}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "icinga", "secret")
	got, err := c.HostsByNames(context.Background(), []string{"sw1.example.com", "sw1.example.com", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].StateText != "ok" || got[0].Address != "10.0.0.1" {
		t.Fatalf("%+v", got)
	}
}

func TestHostsByNamesEmpty(t *testing.T) {
	c := New("http://example", "u", "p")
	got, err := c.HostsByNames(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestUnconfigured(t *testing.T) {
	c := New("", "", "")
	_, err := c.HostsByNames(context.Background(), []string{"a"})
	if err == nil {
		t.Fatal("expected error")
	}
}
