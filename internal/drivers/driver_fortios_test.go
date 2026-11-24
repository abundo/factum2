package drivers

import (
	"io"
	"net/netip"
	"strings"
	"testing"
)

func TestFortiOSRegistered(t *testing.T) {
	if _, ok := SupportedPlatforms["fortios"]; !ok {
		t.Fatal("fortios not in SupportedPlatforms")
	}
	if _, err := NewDriver(DriverParam{Platform: "fortios", Name: "fw1"}); err == nil {
		t.Fatal("fortios driver without credentials succeeded")
	}
}

const fortiosShow = `
config system interface
    edit "port1"
        set vdom "root"
        set type physical
        set alias "uplink-a"
    next
    edit "port2"
        set vdom "root"
        set type physical
    next
    edit "port3"
        set vdom "root"
        set ip 192.0.2.1 255.255.255.0
        set type physical
        set description "wan"
    next
    edit "agg1"
        set vdom "root"
        set type aggregate
        set member "port1" "port2"
        set lacp-mode active
        set description "to core"
    next
    edit "port9"
        set vdom "root"
        set type physical
        set status down
    next
    edit "red1"
        set vdom "root"
        set type redundant
        config member
            edit "port9"
            next
        end
    next
    edit "vlan10"
        set vdom "cust"
        set vrf 2
        set ip 10.0.10.1/24
        set interface "agg1"
        set vlanid 10
        set secondary-ip enable
        config secondaryip
            edit 1
                set ip 10.0.10.2 255.255.255.0
            next
        end
        config ipv6
            set ip6-address 2001:db8:10::1/64
            config ip6-extra-addr
                edit 2001:db8:10::2/64
                next
            end
        end
    next
    edit "dhcp1"
        set vdom "root"
        set mode dhcp
        set type physical
        set ip 0.0.0.0 0.0.0.0
    next
    edit "lo0"
        set vdom "root"
        set type loopback
    next
end
`

func TestParseFortiOSInterfaces(t *testing.T) {
	cfg, adminDown, err := parseFortiOSInterfaces(fortiosShow)
	if err != nil {
		t.Fatal(err)
	}
	port1 := cfg.InterfacesByName["port1"]
	if port1 == nil || port1.Type != "other" || port1.Description != "uplink-a" || port1.Lag != "agg1" || !port1.LagKnown || port1.VRF != "" {
		t.Fatalf("port1 = %+v", port1)
	}
	port2 := cfg.InterfacesByName["port2"]
	if port2 == nil || port2.Lag != "agg1" {
		t.Fatalf("port2 = %+v", port2)
	}
	agg := cfg.InterfacesByName["agg1"]
	if agg == nil || agg.Type != "lag" || agg.Description != "to core" || agg.Lag != "" {
		t.Fatalf("agg1 = %+v", agg)
	}
	port3 := cfg.InterfacesByName["port3"]
	if port3 == nil || port3.Description != "wan" || len(port3.IPAddresses) != 1 || port3.IPAddresses[0].Address != netip.MustParsePrefix("192.0.2.1/24") {
		t.Fatalf("port3 = %+v", port3)
	}
	port9 := cfg.InterfacesByName["port9"]
	if port9 == nil || port9.Lag != "red1" || !adminDown["port9"] {
		t.Fatalf("port9 = %+v admin=%v", port9, adminDown["port9"])
	}
	red := cfg.InterfacesByName["red1"]
	if red == nil || red.Type != "lag" {
		t.Fatalf("red1 = %+v", red)
	}
	vlan := cfg.InterfacesByName["vlan10"]
	if vlan == nil || vlan.Type != "virtual" || vlan.Parent != "agg1" || vlan.VlanID != "10" || vlan.VRF != "cust:vrf2" || vlan.Lag != "" {
		t.Fatalf("vlan10 = %+v", vlan)
	}
	if len(vlan.IPAddresses) != 4 {
		t.Fatalf("vlan10 addresses = %+v", vlan.IPAddresses)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.10.1/24"),
		netip.MustParsePrefix("10.0.10.2/24"),
		netip.MustParsePrefix("2001:db8:10::1/64"),
		netip.MustParsePrefix("2001:db8:10::2/64"),
	}
	for i, p := range want {
		if vlan.IPAddresses[i].Address != p || vlan.IPAddresses[i].VRF != "cust:vrf2" {
			t.Fatalf("vlan10 address %d = %+v", i, vlan.IPAddresses[i])
		}
	}
	if cfg.VRFs["cust:vrf2"] == nil || len(cfg.VRFs["cust:vrf2"].Interfaces) != 1 {
		t.Fatalf("vrf = %+v", cfg.VRFs["cust:vrf2"])
	}
	dhcp := cfg.InterfacesByName["dhcp1"]
	if dhcp == nil || len(dhcp.IPAddresses) != 0 {
		t.Fatalf("dhcp1 = %+v", dhcp)
	}
	lo := cfg.InterfacesByName["lo0"]
	if lo == nil || lo.Type != "virtual" {
		t.Fatalf("lo0 = %+v", lo)
	}
	if _, ok := cfg.InterfacesByName["port1"]; !ok {
		t.Fatal("missing port1")
	}
}

func TestFortiOSLiveAddressesReplaceConfig(t *testing.T) {
	cfg, _, err := parseFortiOSInterfaces(fortiosShow)
	if err != nil {
		t.Fatal(err)
	}
	v4, ok := parseFortiOSIPv4List(`
IP=192.0.2.1->192.0.2.1/255.255.255.0 index=3 devname=port3
IP=10.0.10.1->10.0.10.1/255.255.255.0 index=8 devname=vlan10
IP=198.51.100.20->198.51.100.20/24 index=9 devname=dhcp1
IP=127.0.0.1->127.0.0.1/255.0.0.0 index=1 devname=root
`)
	if !ok {
		t.Fatal("ipv4 list not recognized")
	}
	fortiosReplaceFamily(cfg, v4, false)
	v6, ok := parseFortiOSIPv6List(`
dev=8 devname=vlan10 flag=P scope=0 prefix=64 addr=2001:db8:10::1
dev=8 devname=vlan10 flag=P scope=0 prefix=64 addr=fe80::1
dev=3 devname=port3 flag=P scope=0 prefix=64 addr=2001:db8::10/64
`)
	if !ok {
		t.Fatal("ipv6 list not recognized")
	}
	fortiosReplaceFamily(cfg, v6, true)
	dhcp := cfg.InterfacesByName["dhcp1"]
	if len(dhcp.IPAddresses) != 1 || dhcp.IPAddresses[0].Address != netip.MustParsePrefix("198.51.100.20/24") {
		t.Fatalf("dhcp1 = %+v", dhcp.IPAddresses)
	}
	vlan := cfg.InterfacesByName["vlan10"]
	if len(vlan.IPAddresses) != 2 {
		t.Fatalf("vlan10 = %+v", vlan.IPAddresses)
	}
	if vlan.IPAddresses[0].Address != netip.MustParsePrefix("10.0.10.1/24") || vlan.IPAddresses[0].VRF != "cust:vrf2" {
		t.Fatalf("vlan10 v4 = %+v", vlan.IPAddresses[0])
	}
	if vlan.IPAddresses[1].Address != netip.MustParsePrefix("2001:db8:10::1/64") {
		t.Fatalf("vlan10 v6 = %+v", vlan.IPAddresses[1])
	}
	port3 := cfg.InterfacesByName["port3"]
	if len(port3.IPAddresses) != 2 || port3.IPAddresses[1].Address != netip.MustParsePrefix("2001:db8::10/64") {
		t.Fatalf("port3 = %+v", port3.IPAddresses)
	}
}

func TestFortiOSReadPaging(t *testing.T) {
	pr, pw := io.Pipe()
	space := make(chan struct{})
	stdin := &fortiosSpaceOnce{ch: space}
	go func() {
		defer pw.Close()
		if _, err := io.WriteString(pw, "line-one\n--More--"); err != nil {
			return
		}
		<-space
		if _, err := io.WriteString(pw, "\b\b\b\b\b\b\b\bline-two\nset description \"Need More: fiber\"\n--More-- "); err != nil {
			return
		}
		<-space
		_, _ = io.WriteString(pw, "\b \b \b \b \b \b \b \b\r\x1b[Kset alias \"--More--\"\n")
	}()
	got, err := fortiosReadPaging(stdin, pr)
	if err != nil {
		t.Fatal(err)
	}
	want := "line-one\nline-two\nset description \"Need More: fiber\"\nset alias \"--More--\"\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if fortiosPaged(got) {
		t.Fatal("description was treated as a pager prompt")
	}
	if stdin.n != 2 {
		t.Fatalf("spaces = %d", stdin.n)
	}
}

type fortiosSpaceOnce struct {
	ch chan struct{}
	n  int
}

func (w *fortiosSpaceOnce) Write(p []byte) (int, error) {
	if strings.Contains(string(p), " ") {
		w.n++
		w.ch <- struct{}{}
	}
	return len(p), nil
}

func TestParseFortiOSInterfacesRejectsPartial(t *testing.T) {
	if _, _, err := parseFortiOSInterfaces("config system global\nend\n"); err == nil {
		t.Fatal("missing interface table succeeded")
	}
	if _, _, err := parseFortiOSInterfaces("config system interface\n--More--\n"); err == nil {
		t.Fatal("paged output succeeded")
	}
}

func TestFortiOSLinkStatus(t *testing.T) {
	links := parseFortiOSNetlink(`
if=port1 family=00 type=1 index=4 mtu=1500 link=0 master=0
ref=12 state=start present flags=up broadcast run multicast
if=port9 family=00 type=1 index=9 mtu=1500 link=0 master=0
ref=1 state=start present flags=broadcast multicast
`)
	if links["port1"].Index != 4 {
		t.Fatalf("port1 = %+v", links["port1"])
	}
	admin, oper := fortiosLinkStatus("port1", false, links)
	if admin != "UP" || oper != "UP" {
		t.Fatalf("port1 status %s %s", admin, oper)
	}
	admin, oper = fortiosLinkStatus("port9", true, links)
	if admin != "DOWN" || oper != "DOWN" {
		t.Fatalf("port9 status %s %s", admin, oper)
	}
	admin, oper = fortiosLinkStatus("dhcp1", false, links)
	if admin != "UP" || oper != "UP" {
		t.Fatalf("missing link status %s %s", admin, oper)
	}
}

const fortiosLLDPSample = `
1 port.index: 4
1 port.txt: port1
1 chassis.data: aa:bb:cc:dd:ee:01
1 port.id.type: 5
1 port.id.type.txt: interface-name
1 port.id.data: Port-Channel10
1 system.name.data: core-sw.example.net
1 aggregation.status: 3
1 aggregation.status.txt: capable aggregated
2 port.index: 5
2 port.txt: port2
2 chassis.data: aa:bb:cc:dd:ee:01
2 port.id.type: 5
2 port.id.type.txt: interface-name
2 port.id.data: Port-Channel10
2 system.name.data: core-sw.example.net
2 aggregation.status: 3
3 port.index: 6
3 port.txt: port3
3 chassis.data: 11:22:33:44:55:66
3 port.id.type: 3
3 port.id.type.txt: mac
3 port.id.data: 11:22:33:44:55:66
3 system.name.data: phone
4 port.txt: port3
4 chassis.data: 11:22:33:44:55:77
4 port.id.type: 5
4 port.id.type.txt: interface-name
4 port.id.data: Gi0/1
4 system.name.data: edge.example.net
5 port.txt: port1
5 chassis.data: aa:bb:cc:dd:ee:01
5 port.id.type: 5
5 port.id.type.txt: interface-name
5 port.id.data: Gi1/0/1
5 system.name.data: core-sw.example.net
6 port.txt: port2
6 chassis.data: aa:bb:cc:dd:ee:01
6 port.id.type: 5
6 port.id.type.txt: interface-name
6 port.id.data: Gi1/0/2
6 system.name.data: core-sw.example.net
`

func TestParseFortiOSLLDP(t *testing.T) {
	cfg, _, err := parseFortiOSInterfaces(fortiosShow)
	if err != nil {
		t.Fatal(err)
	}
	got := fortiosCollapseNeighbors(parseFortiOSLLDP(fortiosLLDPSample, nil), fortiosMemberOf(cfg))
	if len(got) != 4 {
		for _, n := range got {
			t.Logf("%+v", n)
		}
		t.Fatalf("neighbors = %d, want 4", len(got))
	}
	if got[0].LocalInterface != "agg1" || got[0].RemoteInterface != "Port-Channel10" || got[0].RemoteName != "core-sw.example.net" || got[0].SystemID != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("lag neighbor = %+v", got[0])
	}
	if got[1].LocalInterface != "port3" || got[1].RemoteInterface != "Gi0/1" || got[1].RemoteName != "edge.example.net" {
		t.Fatalf("port3 neighbor = %+v", got[1])
	}
	if got[2].LocalInterface != "port1" || got[2].RemoteInterface != "Gi1/0/1" {
		t.Fatalf("member neighbor = %+v", got[2])
	}
	if got[3].LocalInterface != "port2" || got[3].RemoteInterface != "Gi1/0/2" {
		t.Fatalf("member neighbor = %+v", got[3])
	}
}

func TestParseFortiOSLLDPSummary(t *testing.T) {
	text := `
1 port 24 mac AC:8F:F8:4B:DA:0C chassis AC:8F:F8:4B:D9:7D port 'Ethernet48' system 'sw1'
2 port 'wan1' 5 mac E0:23:FF:AE:66:5D chassis E0:23:FF:AE:66:4E port 'port15' system 'rtr'
3 port 'port1' 4 mac 00:11:22:33:44:55 chassis 00:11:22:33:44:66 port 00:11:22:33:44:55 system 'baremac'
`
	got := parseFortiOSLLDP(text, map[int]string{24: "port29"})
	if len(got) != 2 {
		t.Fatalf("summary neighbors = %+v", got)
	}
	if got[0].LocalInterface != "port29" || got[0].RemoteInterface != "Ethernet48" || got[0].RemoteName != "sw1" {
		t.Fatalf("old summary = %+v", got[0])
	}
	if got[1].LocalInterface != "wan1" || got[1].RemoteInterface != "port15" {
		t.Fatalf("new summary = %+v", got[1])
	}
}

func TestParseFortiOSLLDPNamedIndex(t *testing.T) {
	text := `
lldprx.neighbor.1.port.desc.data: TenGigabitEthernet1/0/1
lldprx.neighbor.1.port.index: 4
lldprx.neighbor.1.chassis.data: aa:bb:cc:00:00:01
lldprx.neighbor.1.port.id.type: 5
lldprx.neighbor.1.port.id.type.txt: interface-name
lldprx.neighbor.1.port.id.data: Te1/0/1
lldprx.neighbor.1.system.name.data: sw1
`
	got := parseFortiOSLLDP(text, map[int]string{4: "wan1"})
	if len(got) != 1 || got[0].LocalInterface != "wan1" || got[0].RemoteInterface != "Te1/0/1" {
		t.Fatalf("details = %+v", got)
	}
}

func TestFortiOSSingleMemberStaysOnMember(t *testing.T) {
	cfg, _, err := parseFortiOSInterfaces(fortiosShow)
	if err != nil {
		t.Fatal(err)
	}
	ns := []*Neighbor{{
		LocalInterface:  "port1",
		RemoteName:      "core-sw",
		RemoteInterface: "Port-Channel10",
		SystemID:        "aa:bb:cc:dd:ee:01",
	}}
	got := fortiosCollapseNeighbors(ns, fortiosMemberOf(cfg))
	if len(got) != 1 || got[0].LocalInterface != "port1" {
		t.Fatalf("single member = %+v", got)
	}
}

func TestParseFortiOSVersion(t *testing.T) {
	ver := parseFortiOSVersion("Version: FortiGate-1100E v6.4.10,build2005,210216 (GA)\nSerial-Number: FG1K5D0000000000\n")
	if ver.ModelName != "FortiGate-1100E" || !strings.HasPrefix(ver.Version, "v6.4.10") || ver.SerialNumber != "FG1K5D0000000000" {
		t.Fatalf("version = %+v", ver)
	}
}

func TestFortiOSCLIFailed(t *testing.T) {
	if !fortiosCLIFailed("Unknown action 0\nCommand fail. Return code -1\n") {
		t.Fatal("expected command failure")
	}
	if fortiosCLIFailed("config system interface\nend\n") {
		t.Fatal("interface config flagged as failure")
	}
}
