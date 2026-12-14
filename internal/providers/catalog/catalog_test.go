package catalog

import "testing"

func TestMatcherAndQueries(t *testing.T) {
	m, err := Matcher(SeriesTarget{Instance: "10.0.0.1", IfName: "Ethernet1"})
	if err != nil {
		t.Fatal(err)
	}
	if m != `instance="10.0.0.1",ifName="Ethernet1"` {
		t.Fatalf("matcher %q", m)
	}

	alias, q, err := InstantQuery(MetricInterfaceTxBps, SeriesTarget{Instance: "10.0.0.1", IfName: `Eth"1`}, "5m")
	if err != nil {
		t.Fatal(err)
	}
	if alias != MetricInterfaceTxBps {
		t.Fatalf("alias %s", alias)
	}
	want := `8 * rate(ifHCOutOctets{instance="10.0.0.1",ifName="Eth\"1"}[5m])`
	if q != want {
		t.Fatalf("query\n got %s\nwant %s", q, want)
	}

	_, q, err = InstantQuery(MetricInterfaceRxBps, SeriesTarget{Device: "sw.example.com", IfName: "lo"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if q != `8 * rate(ifHCInOctets{device="sw.example.com",ifName="lo"}[5m])` {
		t.Fatalf("rx %s", q)
	}
}

func TestMatcherRequiresIdentity(t *testing.T) {
	if _, err := Matcher(SeriesTarget{IfName: "eth0"}); err == nil {
		t.Fatal("expected error")
	}
	if _, _, err := InstantQuery("nope", SeriesTarget{Instance: "1.2.3.4", IfName: "a"}, ""); err == nil {
		t.Fatal("expected unknown metric")
	}
}

func TestNativeInstantQuery(t *testing.T) {
	alias, q, err := NativeInstantQuery(MetricInterfaceTxBps, 123, "5m")
	if err != nil {
		t.Fatal(err)
	}
	if alias != MetricInterfaceTxBps {
		t.Fatalf("alias %s", alias)
	}
	want := `8 * rate(factum_interface_transmit_bytes_total{resource_id="123"}[5m])`
	if q != want {
		t.Fatalf("got %s want %s", q, want)
	}
	if _, _, err := NativeInstantQuery(MetricInterfaceRxBps, 0, ""); err == nil {
		t.Fatal("expected error for resource_id 0")
	}
}
