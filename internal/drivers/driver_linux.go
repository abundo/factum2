package drivers

// Linux driver. See README-DRIVERS.md. Reads links, addresses, bridges,
// and bonds with iproute2 JSON over an SSH exec channel, and LLDP with
// lldpcli. There is no configuration write path.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/netboxtool"
)

const linuxCmdTimeout = 30 * time.Second

// linuxPathPrefix puts ip and lldpcli on PATH for a non-login SSH command.
// Both live in /usr/sbin or /sbin on Debian and RHEL.
const linuxPathPrefix = "PATH=$PATH:/usr/sbin:/sbin "

type LinuxDriver struct {
	DriverParam DriverParam
}

func init() {
	registerDriver("linux", func(p DriverParam) (DriverClient, error) {
		return NewLinuxDriver(p)
	})
}

func NewLinuxDriver(p DriverParam) (*LinuxDriver, error) {
	if err := validateDriverParam(p); err != nil {
		return nil, err
	}
	return &LinuxDriver{DriverParam: p}, nil
}

var _ DriverClient = (*LinuxDriver)(nil)

func errLinuxUnsupported(op string) error {
	return fmt.Errorf("%s is not supported on linux", op)
}

func (driver *LinuxDriver) run(cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), linuxCmdTimeout)
	defer cancel()
	_, _, addr := sshDialHostPort(driver.DriverParam)
	return sshExecOutput(ctx, driver.DriverParam.Username, driver.DriverParam.Password, addr, linuxPathPrefix+cmd)
}

func (driver *LinuxDriver) Exec(cmd string) (*ExecModel, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, errors.New("missing command")
	}
	out, err := driver.run(cmd)
	if err != nil {
		return nil, err
	}
	return &ExecModel{Result: out}, nil
}

func (driver *LinuxDriver) Version() (*VersionModel, error) {
	out, err := driver.run(`sh -c 'uname -m; echo ---; . /etc/os-release 2>/dev/null; printf "%s\n" "${PRETTY_NAME:-unknown}"; echo ---; cat /sys/class/dmi/id/product_name 2>/dev/null; echo ---; cat /sys/class/dmi/id/product_serial 2>/dev/null'`)
	if err != nil {
		return nil, err
	}
	return parseLinuxVersion(out), nil
}

func (driver *LinuxDriver) RunningConfigGet(bool) (*RunningConfigModel, error) {
	return nil, errLinuxUnsupported("RunningConfigGet")
}

func (driver *LinuxDriver) RunningConfigSave() error {
	return errLinuxUnsupported("RunningConfigSave")
}

func (driver *LinuxDriver) SetInterfaceDescription(intf *netboxtool.NBInterface) error {
	return setInterfaceDescription(driver.SetInterfaceDescriptions, intf)
}

func (driver *LinuxDriver) SetInterfaceDescriptions([]string, []*netboxtool.NBInterface) error {
	return errLinuxUnsupported("SetInterfaceDescriptions")
}

func (driver *LinuxDriver) SetInterfaceVLANs([]string, []*VLANConfig) error {
	return errLinuxUnsupported("SetInterfaceVLANs")
}

func (driver *LinuxDriver) GetInterfacesStatus() ([]*netboxtool.NBInterface, error) {
	_, status, err := driver.inventory()
	return status, err
}

func (driver *LinuxDriver) GetDeviceConfig() (*DeviceConfig, error) {
	cfg, _, err := driver.inventory()
	return cfg, err
}

func (driver *LinuxDriver) inventory() (*DeviceConfig, []*netboxtool.NBInterface, error) {
	linkOut, err := driver.run("ip -json -detail link")
	if err != nil {
		return nil, nil, err
	}
	addrOut, err := driver.run("ip -json addr")
	if err != nil {
		return nil, nil, err
	}
	return parseLinuxInventory(linkOut, addrOut)
}

// GetNeighbors reads LLDP from lldpcli. The SSH user must be able to read
// lldpd's socket. If that command fails and DriverParam.SNMPCommunities is
// set, IEEE LLDP-MIB is tried instead. lldpd answers SNMP only when it was
// started with AgentX (-x) and snmpd is the AgentX master. An empty
// neighbor list is success.
func (driver *LinuxDriver) GetNeighbors() ([]*Neighbor, error) {
	out, err := driver.run("lldpcli show neighbors -f json")
	if err == nil {
		neighbors, parseErr := parseLinuxLLDP(out)
		if parseErr != nil {
			return nil, parseErr
		}
		return neighbors, nil
	}
	if len(driver.DriverParam.SNMPCommunities) == 0 {
		return nil, fmt.Errorf("lldpcli: %w", err)
	}
	neighbors, snmpErr := lldpNeighbors(driver.DriverParam.Name, driver.DriverParam.SNMPCommunities)
	if snmpErr != nil {
		return nil, fmt.Errorf("lldpcli: %w; snmp: %v", err, snmpErr)
	}
	return neighbors, nil
}

func parseLinuxVersion(out string) *VersionModel {
	parts := strings.Split(out, "---")
	ver := &VersionModel{}
	if len(parts) > 0 {
		ver.Architecture = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 {
		ver.Version = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		ver.ModelName = strings.TrimSpace(parts[2])
	}
	if len(parts) > 3 {
		ver.SerialNumber = strings.TrimSpace(parts[3])
	}
	return ver
}

// linuxPlaceholderKinds are the fallback tunnel devices the kernel creates
// with no configuration. A tunnel that has an address or a master is kept.
var linuxPlaceholderKinds = map[string]bool{
	"sit": true, "ipip": true, "gre": true, "gretap": true, "erspan": true,
	"ip6tnl": true, "ip6gre": true, "ip6gretap": true, "vti": true,
}

type linuxLink struct {
	IfName    string   `json:"ifname"`
	IfAlias   string   `json:"ifalias"`
	Flags     []string `json:"flags"`
	OperState string   `json:"operstate"`
	LinkType  string   `json:"link_type"`
	Master    string   `json:"master"`
	LinkInfo  *struct {
		InfoKind      string          `json:"info_kind"`
		InfoSlaveKind string          `json:"info_slave_kind"`
		InfoData      json.RawMessage `json:"info_data"`
	} `json:"linkinfo"`
}

func (l linuxLink) kind() string {
	if l.LinkInfo == nil {
		return ""
	}
	return l.LinkInfo.InfoKind
}

func (l linuxLink) slaveKind() string {
	if l.LinkInfo == nil {
		return ""
	}
	return l.LinkInfo.InfoSlaveKind
}

type linuxAddrInfo struct {
	Family    string `json:"family"`
	Local     string `json:"local"`
	PrefixLen int    `json:"prefixlen"`
	Scope     string `json:"scope"`
	Temporary bool   `json:"temporary"`
}

type linuxAddr struct {
	IfName   string          `json:"ifname"`
	AddrInfo []linuxAddrInfo `json:"addr_info"`
}

func parseLinuxInventory(linkOut, addrOut string) (*DeviceConfig, []*netboxtool.NBInterface, error) {
	var links []linuxLink
	if err := json.Unmarshal([]byte(linuxJSONPayload(linkOut)), &links); err != nil {
		return nil, nil, fmt.Errorf("ip link: %w", err)
	}
	var addrs []linuxAddr
	if err := json.Unmarshal([]byte(linuxJSONPayload(addrOut)), &addrs); err != nil {
		return nil, nil, fmt.Errorf("ip addr: %w", err)
	}
	byName := map[string][]InterfaceAddress{}
	for _, a := range addrs {
		byName[a.IfName] = linuxAddresses(a.AddrInfo)
	}
	kindByName := map[string]string{}
	for _, l := range links {
		if l.IfName != "" {
			kindByName[l.IfName] = l.kind()
		}
	}

	cfg := NewDeviceConfig()
	var status []*netboxtool.NBInterface
	for _, l := range links {
		if l.IfName == "" {
			continue
		}
		hasAddr := len(byName[l.IfName]) > 0
		if linuxSkipLink(l, hasAddr) {
			continue
		}
		iface := linuxInterface(l, kindByName, byName[l.IfName])
		cfg.AddInterface(iface)
		if iface.VRF != "" {
			vrf := cfg.VRFs[iface.VRF]
			if vrf == nil {
				vrf = &VRF{Name: iface.VRF}
				cfg.VRFs[iface.VRF] = vrf
			}
			vrf.Interfaces = append(vrf.Interfaces, iface.Name)
		}
		status = append(status, &netboxtool.NBInterface{
			Name:               iface.Name,
			Description:        iface.Description,
			Type:               iface.Type,
			InterfaceStatus:    linuxAdminStatus(l.Flags),
			LineProtocolStatus: linuxOperStatus(l.OperState, l.Flags),
		})
	}
	return cfg, status, nil
}

func linuxSkipLink(l linuxLink, hasAddr bool) bool {
	kind := l.kind()
	if kind == "ifb" {
		return true
	}
	if kind == "vrf" && !hasAddr {
		return true
	}
	if linuxPlaceholderKinds[kind] && !hasAddr && l.Master == "" {
		return true
	}
	return false
}

func linuxInterface(l linuxLink, kindByName map[string]string, addrs []InterfaceAddress) *Interface {
	kind := l.kind()
	slave := l.slaveKind()
	if slave == "" && l.Master != "" {
		switch kindByName[l.Master] {
		case "bridge":
			slave = "bridge"
		case "bond", "team":
			slave = "bond"
		case "vrf":
			slave = "vrf"
		}
	}
	iface := &Interface{
		Name:        l.IfName,
		Description: strings.TrimSpace(l.IfAlias),
		Type:        linuxInterfaceType(kind, l.LinkType),
		IPAddresses: addrs,
		BridgeKnown: true,
		LagKnown:    true,
	}
	switch slave {
	case "bridge":
		iface.Bridge = l.Master
	case "bond":
		iface.Lag = l.Master
	case "vrf":
		iface.VRF = l.Master
	}
	if kind == "vrf" && iface.VRF == "" {
		iface.VRF = l.IfName
	}
	if parent, vlanID, ok := linuxParent(kind, l); ok {
		iface.Parent = parent
		if vlanID != "" {
			iface.VlanID = vlanID
		}
	}
	for i := range iface.IPAddresses {
		iface.IPAddresses[i].VRF = iface.VRF
	}
	return iface
}

func linuxInterfaceType(kind, linkType string) string {
	switch kind {
	case "bridge":
		return "bridge"
	case "bond", "team":
		return "lag"
	case "vlan", "veth", "dummy", "wireguard", "vxlan", "macvlan", "ipvlan",
		"macvtap", "geneve", "tun", "tap", "gre", "gretap", "ipip", "sit", "vti":
		return "virtual"
	}
	if linkType == "loopback" || kind == "vrf" {
		return "virtual"
	}
	return "other"
}

func linuxParent(kind string, l linuxLink) (parent, vlanID string, ok bool) {
	switch kind {
	case "vlan", "macvlan", "ipvlan", "macvtap", "vxlan":
	default:
		return "", "", false
	}
	if l.LinkInfo == nil || len(l.LinkInfo.InfoData) == 0 {
		return "", "", false
	}
	var data struct {
		ID   int    `json:"id"`
		Link string `json:"link"`
	}
	if err := json.Unmarshal(l.LinkInfo.InfoData, &data); err != nil {
		return "", "", false
	}
	if data.Link == "" {
		return "", "", false
	}
	if kind == "vlan" && data.ID > 0 {
		return data.Link, fmt.Sprintf("%d", data.ID), true
	}
	return data.Link, "", true
}

func linuxAddresses(infos []linuxAddrInfo) []InterfaceAddress {
	var out []InterfaceAddress
	for _, info := range infos {
		if info.Temporary || info.Local == "" {
			continue
		}
		if info.Family != "inet" && info.Family != "inet6" {
			continue
		}
		if info.Scope != "global" {
			continue
		}
		prefix, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", info.Local, info.PrefixLen))
		if err != nil {
			continue
		}
		out = append(out, InterfaceAddress{Address: prefix})
	}
	return out
}

func linuxAdminStatus(flags []string) string {
	for _, f := range flags {
		if f == "UP" {
			return "UP"
		}
	}
	return "DOWN"
}

func linuxOperStatus(oper string, flags []string) string {
	switch strings.ToUpper(oper) {
	case "UP":
		return "UP"
	case "DOWN", "LOWERLAYERDOWN", "NOTPRESENT":
		return "DOWN"
	}
	for _, f := range flags {
		if f == "LOWER_UP" {
			return "UP"
		}
	}
	return "DOWN"
}

// linuxLLDPPortKeep are lldpcli port-id subtypes that name an interface.
// mac and ip are dropped, matching the SNMP LLDP-MIB reader.
var linuxLLDPPortKeep = map[string]bool{
	"ifname": true, "ifalias": true, "local": true,
}

func parseLinuxLLDP(out string) ([]*Neighbor, error) {
	payload := linuxJSONPayload(out)
	if payload == "" {
		return nil, errors.New("lldpcli: empty output")
	}
	var doc struct {
		LLDP struct {
			Interface json.RawMessage `json:"interface"`
		} `json:"lldp"`
	}
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return nil, fmt.Errorf("lldpcli: %w", err)
	}
	if len(bytes.TrimSpace(doc.LLDP.Interface)) == 0 || string(bytes.TrimSpace(doc.LLDP.Interface)) == "null" {
		return nil, nil
	}
	named, err := linuxNamedObjects(doc.LLDP.Interface)
	if err != nil {
		return nil, fmt.Errorf("lldpcli: %w", err)
	}
	var neighbors []*Neighbor
	for _, n := range named {
		bodies, err := linuxNeighborBodies(n.Raw)
		if err != nil {
			return nil, fmt.Errorf("lldpcli: %w", err)
		}
		for _, body := range bodies {
			neighbor, ok, err := linuxOneNeighbor(n.Name, body)
			if err != nil {
				return nil, err
			}
			if ok {
				neighbors = append(neighbors, neighbor)
			}
		}
	}
	return neighbors, nil
}

func linuxOneNeighbor(local string, body json.RawMessage) (*Neighbor, bool, error) {
	var row struct {
		Chassis json.RawMessage `json:"chassis"`
		Port    struct {
			ID struct {
				Type  string          `json:"type"`
				Value json.RawMessage `json:"value"`
			} `json:"id"`
		} `json:"port"`
	}
	if err := json.Unmarshal(body, &row); err != nil {
		return nil, false, fmt.Errorf("lldpcli: %w", err)
	}
	if !linuxLLDPPortKeep[strings.ToLower(row.Port.ID.Type)] {
		return nil, false, nil
	}
	remoteIf := linuxJSONString(row.Port.ID.Value)
	if remoteIf == "" || local == "" {
		return nil, false, nil
	}
	remoteName, systemID := linuxChassis(row.Chassis)
	if remoteName == "" {
		return nil, false, nil
	}
	return &Neighbor{
		LocalInterface:  local,
		RemoteName:      remoteName,
		RemoteInterface: remoteIf,
		SystemID:        systemID,
	}, true, nil
}

func linuxChassis(raw json.RawMessage) (name, systemID string) {
	named, err := linuxNamedObjects(raw)
	if err != nil || len(named) == 0 {
		return "", ""
	}
	name = named[0].Name
	var id struct {
		ID struct {
			Value json.RawMessage `json:"value"`
		} `json:"id"`
	}
	if json.Unmarshal(named[0].Raw, &id) == nil {
		systemID = linuxJSONString(id.ID.Value)
	}
	return name, systemID
}

type linuxNamed struct {
	Name string
	Raw  json.RawMessage
}

// linuxNamedObjects accepts the object-or-array shape lldpcli uses: one
// interface is {"eth0": {...}}, several are [{"eth0": {...}}, {"eth1": {...}}].
func linuxNamedObjects(raw json.RawMessage) ([]linuxNamed, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	switch raw[0] {
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		names := make([]string, 0, len(obj))
		for n := range obj {
			names = append(names, n)
		}
		sort.Strings(names)
		out := make([]linuxNamed, 0, len(names))
		for _, n := range names {
			out = append(out, linuxNamed{Name: n, Raw: obj[n]})
		}
		return out, nil
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, err
		}
		var out []linuxNamed
		for _, el := range arr {
			part, err := linuxNamedObjects(el)
			if err != nil {
				return nil, err
			}
			out = append(out, part...)
		}
		return out, nil
	default:
		return nil, errors.New("expected a JSON object or array")
	}
}

func linuxNeighborBodies(raw json.RawMessage) ([]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] != '[' {
		return []json.RawMessage{raw}, nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

func linuxJSONString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ""
		}
		return s
	}
	return string(raw)
}

func linuxJSONPayload(out string) string {
	out = strings.TrimSpace(out)
	for i, r := range out {
		if r == '{' || r == '[' {
			return out[i:]
		}
	}
	return out
}
