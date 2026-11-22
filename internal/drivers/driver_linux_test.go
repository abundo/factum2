package drivers

import (
	"net/netip"
	"strings"
	"testing"
)

func TestLinuxRegistered(t *testing.T) {
	if _, ok := SupportedPlatforms["linux"]; !ok {
		t.Fatal("linux not in SupportedPlatforms")
	}
	if _, err := NewDriver(DriverParam{Platform: "linux", Name: "host1"}); err == nil {
		t.Fatal("linux driver without credentials succeeded")
	}
}

func TestParseLinuxInventory(t *testing.T) {
	links := `[
		{"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"operstate":"UNKNOWN","link_type":"loopback"},
		{"ifname":"eth0","ifalias":"uplink","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether"},
		{"ifname":"eth1","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether","master":"br0","linkinfo":{"info_slave_kind":"bridge"}},
		{"ifname":"eth2","flags":["BROADCAST","MULTICAST"],"operstate":"DOWN","link_type":"ether","master":"bond0","linkinfo":{"info_slave_kind":"bond"}},
		{"ifname":"eth0.100","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether","linkinfo":{"info_kind":"vlan","info_data":{"id":100,"link":"eth0"}}},
		{"ifname":"br0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether","linkinfo":{"info_kind":"bridge"}},
		{"ifname":"bond0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether","master":"br0","linkinfo":{"info_kind":"bond","info_slave_kind":"bridge"}},
		{"ifname":"vrf-blue","flags":["NOARP","UP"],"operstate":"UP","linkinfo":{"info_kind":"vrf"}},
		{"ifname":"eth3","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"operstate":"UP","link_type":"ether","master":"vrf-blue","linkinfo":{"info_slave_kind":"vrf"}},
		{"ifname":"sit0","flags":["NOARP"],"operstate":"DOWN","linkinfo":{"info_kind":"sit"}},
		{"ifname":"gre1","flags":["POINTOPOINT","NOARP","UP","LOWER_UP"],"operstate":"UNKNOWN","linkinfo":{"info_kind":"gre"}}
	]`
	addrs := `[
		{"ifname":"lo","addr_info":[
			{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host"},
			{"family":"inet","local":"10.255.0.1","prefixlen":32,"scope":"global"}
		]},
		{"ifname":"eth0","addr_info":[
			{"family":"inet","local":"192.0.2.10","prefixlen":24,"scope":"global"},
			{"family":"inet6","local":"fe80::1","prefixlen":64,"scope":"link"},
			{"family":"inet6","local":"2001:db8::10","prefixlen":64,"scope":"global","temporary":true}
		]},
		{"ifname":"eth3","addr_info":[
			{"family":"inet","local":"198.51.100.8","prefixlen":24,"scope":"global"}
		]},
		{"ifname":"gre1","addr_info":[
			{"family":"inet","local":"203.0.113.1","prefixlen":30,"scope":"global"}
		]}
	]`
	cfg, status, err := parseLinuxInventory(links, addrs)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.InterfacesByName["sit0"]; ok {
		t.Fatal("unconfigured sit0 was kept")
	}
	if _, ok := cfg.InterfacesByName["vrf-blue"]; ok {
		t.Fatal("vrf device without an address was kept")
	}

	eth0 := cfg.InterfacesByName["eth0"]
	if eth0 == nil || eth0.Type != "other" || eth0.Description != "uplink" || !eth0.BridgeKnown || !eth0.LagKnown {
		t.Fatalf("eth0 = %+v", eth0)
	}
	if len(eth0.IPAddresses) != 1 || eth0.IPAddresses[0].Address != netip.MustParsePrefix("192.0.2.10/24") {
		t.Fatalf("eth0 addresses = %+v", eth0.IPAddresses)
	}

	lo := cfg.InterfacesByName["lo"]
	if lo == nil || lo.Type != "virtual" || len(lo.IPAddresses) != 1 || lo.IPAddresses[0].Address != netip.MustParsePrefix("10.255.0.1/32") {
		t.Fatalf("lo = %+v", lo)
	}

	eth1 := cfg.InterfacesByName["eth1"]
	if eth1 == nil || eth1.Bridge != "br0" || eth1.Lag != "" {
		t.Fatalf("eth1 = %+v", eth1)
	}
	eth2 := cfg.InterfacesByName["eth2"]
	if eth2 == nil || eth2.Lag != "bond0" || eth2.Bridge != "" {
		t.Fatalf("eth2 = %+v", eth2)
	}
	vlan := cfg.InterfacesByName["eth0.100"]
	if vlan == nil || vlan.Type != "virtual" || vlan.Parent != "eth0" || vlan.VlanID != "100" {
		t.Fatalf("eth0.100 = %+v", vlan)
	}
	br := cfg.InterfacesByName["br0"]
	if br == nil || br.Type != "bridge" || br.Bridge != "" {
		t.Fatalf("br0 = %+v", br)
	}
	bond := cfg.InterfacesByName["bond0"]
	if bond == nil || bond.Type != "lag" || bond.Bridge != "br0" || bond.Lag != "" {
		t.Fatalf("bond0 = %+v", bond)
	}
	eth3 := cfg.InterfacesByName["eth3"]
	if eth3 == nil || eth3.VRF != "vrf-blue" || len(eth3.IPAddresses) != 1 || eth3.IPAddresses[0].VRF != "vrf-blue" {
		t.Fatalf("eth3 = %+v", eth3)
	}
	if cfg.VRFs["vrf-blue"] == nil || len(cfg.VRFs["vrf-blue"].Interfaces) != 1 {
		t.Fatalf("vrf = %+v", cfg.VRFs["vrf-blue"])
	}
	gre := cfg.InterfacesByName["gre1"]
	if gre == nil || gre.Type != "virtual" || len(gre.IPAddresses) != 1 {
		t.Fatalf("gre1 = %+v", gre)
	}

	byName := map[string]*struct{ admin, oper string }{}
	for _, s := range status {
		byName[s.Name] = &struct{ admin, oper string }{s.InterfaceStatus, s.LineProtocolStatus}
	}
	if byName["eth0"].admin != "UP" || byName["eth0"].oper != "UP" {
		t.Fatalf("eth0 status = %+v", byName["eth0"])
	}
	if byName["eth2"].admin != "DOWN" || byName["eth2"].oper != "DOWN" {
		t.Fatalf("eth2 status = %+v", byName["eth2"])
	}
	if byName["lo"].oper != "UP" {
		t.Fatalf("lo status = %+v", byName["lo"])
	}
	if byName["gre1"].oper != "UP" {
		t.Fatalf("gre1 status = %+v, LOWER_UP should be up", byName["gre1"])
	}
}

func TestParseLinuxLLDP(t *testing.T) {
	one := []byte(`{"lldp":{"interface":{"eth0":{"chassis":{"sw1.example.com":{"id":{"type":"mac","value":"00:11:22:33:44:55"}}},"port":{"id":{"type":"ifname","value":"Gi1/0/1"}}}}}}`)
	got, err := parseLinuxLLDP(string(one))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LocalInterface != "eth0" || got[0].RemoteName != "sw1.example.com" || got[0].RemoteInterface != "Gi1/0/1" || got[0].SystemID != "00:11:22:33:44:55" {
		t.Fatalf("one = %+v", got)
	}

	many := `notice
	{"lldp":{"interface":[
		{"eth1":{"chassis":{"sw2":{"id":{"type":"mac","value":"aa:bb:cc:dd:ee:ff"}}},"port":{"id":{"type":"mac","value":"11:22:33:44:55:66"}}}},
		{"eth2":[{"chassis":{"sw3":{"id":{"type":"mac","value":"01:02:03:04:05:06"}}},"port":{"id":{"type":"local","value":7}}}]}
	]}}`
	got, err = parseLinuxLLDP(many)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LocalInterface != "eth2" || got[0].RemoteName != "sw3" || got[0].RemoteInterface != "7" {
		t.Fatalf("many = %+v", got)
	}

	empty, err := parseLinuxLLDP(`{"lldp":{}}`)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
	if _, err := parseLinuxLLDP("not json"); err == nil || !strings.Contains(err.Error(), "lldpcli") {
		t.Fatalf("bad json err = %v", err)
	}
}

func TestParseLinuxVersion(t *testing.T) {
	got := parseLinuxVersion("x86_64\n---\nDebian GNU/Linux 12 (bookworm)\n---\nKVM\n---\n")
	if got.Architecture != "x86_64" || got.Version != "Debian GNU/Linux 12 (bookworm)" || got.ModelName != "KVM" || got.SerialNumber != "" {
		t.Fatalf("version = %+v", got)
	}
}
