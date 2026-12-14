package drivers

import "testing"

func TestNetconfDialPort(t *testing.T) {
	if got := NetconfDialPort("openroadm", 2022); got != "2022" {
		t.Fatalf("openroadm = %q", got)
	}
	if got := NetconfDialPort("EOS", 830); got != "830" {
		t.Fatalf("eos = %q", got)
	}
	if got := NetconfDialPort("openroadm", 0); got != "" {
		t.Fatalf("unset = %q", got)
	}
	if got := NetconfDialPort("vrp", 2022); got != "" {
		t.Fatalf("vrp = %q, SSH platforms must stay on 22", got)
	}
}
