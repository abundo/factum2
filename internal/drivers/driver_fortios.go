package drivers

// FortiOS driver. See README-DRIVERS.md. Read-only SSH exec: show system
// interface for links, diagnose ip/ipv6 address list for addresses, and
// diagnose lldprx (or diagnose lldp rx) for neighbors. LAG members that
// learn the same remote port are reported once, on the aggregate.
//
// FortiOS has no per-session pager command. config system console is
// global and saved, so this driver does not change it. A --More-- prompt
// on the exec channel is answered with a space and removed from the text.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/netboxtool"
)

const fortiosCmdTimeout = 60 * time.Second

// fortiosLLDPCommands is tried in order. FortiOS 7.6.3 renamed
// "diagnose lldprx" to "diagnose lldp rx". Summary is the fallback when
// details is not implemented. An empty success is no neighbors.
var fortiosLLDPCommands = []string{
	"diagnose lldprx neighbor details",
	"diagnose lldp rx neighbor details",
	"diagnose lldprx neighbor summary",
	"diagnose lldp rx neighbor summary",
}

type FortiOSDriver struct {
	DriverParam DriverParam
}

func init() {
	registerDriver("fortios", func(p DriverParam) (DriverClient, error) {
		return NewFortiOSDriver(p)
	})
}

func NewFortiOSDriver(p DriverParam) (*FortiOSDriver, error) {
	if err := validateDriverParam(p); err != nil {
		return nil, err
	}
	return &FortiOSDriver{DriverParam: p}, nil
}

var _ DriverClient = (*FortiOSDriver)(nil)

func errFortiOSUnsupported(op string) error {
	return fmt.Errorf("%s is not supported on fortios", op)
}

func (driver *FortiOSDriver) run(cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fortiosCmdTimeout)
	defer cancel()
	_, _, addr := sshDialHostPort(driver.DriverParam)
	out, err := sshExecOutputRead(ctx, driver.DriverParam.Username, driver.DriverParam.Password, addr, cmd, fortiosReadPaging)
	if fortiosPaged(out) {
		return out, errFortiOSPaged
	}
	return out, err
}

// errFortiOSPaged means a --More-- prompt survived the session reader.
// Parsing that text would drop every interface after the first page.
var errFortiOSPaged = errors.New("fortios: CLI output still contains --More--")

func (driver *FortiOSDriver) Exec(cmd string) (*ExecModel, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, errors.New("missing command")
	}
	out, err := driver.run(cmd)
	if err != nil {
		return nil, err
	}
	if fortiosCLIFailed(out) {
		return nil, errors.New(strings.TrimSpace(out))
	}
	return &ExecModel{Result: out}, nil
}

func (driver *FortiOSDriver) Version() (*VersionModel, error) {
	out, err := driver.run("get system status")
	if err != nil {
		return nil, err
	}
	if fortiosCLIFailed(out) {
		return nil, errors.New(strings.TrimSpace(out))
	}
	return parseFortiOSVersion(out), nil
}

func (driver *FortiOSDriver) RunningConfigGet(bool) (*RunningConfigModel, error) {
	return nil, errFortiOSUnsupported("RunningConfigGet")
}

func (driver *FortiOSDriver) RunningConfigSave() error {
	return errFortiOSUnsupported("RunningConfigSave")
}

func (driver *FortiOSDriver) SetInterfaceDescription(intf *netboxtool.NBInterface) error {
	return setInterfaceDescription(driver.SetInterfaceDescriptions, intf)
}

func (driver *FortiOSDriver) SetInterfaceDescriptions([]string, []*netboxtool.NBInterface) error {
	return errFortiOSUnsupported("SetInterfaceDescriptions")
}

func (driver *FortiOSDriver) SetInterfaceVLANs([]string, []*VLANConfig) error {
	return errFortiOSUnsupported("SetInterfaceVLANs")
}

func (driver *FortiOSDriver) GetInterfacesStatus() ([]*netboxtool.NBInterface, error) {
	cfg, adminDown, err := driver.load()
	if err != nil {
		return nil, err
	}
	links := map[string]fortiosLink{}
	if out, err := driver.run("diagnose netlink interface list"); err == nil && !fortiosCLIFailed(out) {
		links = parseFortiOSNetlink(out)
	}
	var status []*netboxtool.NBInterface
	for _, iface := range cfg.Interfaces {
		admin, oper := fortiosLinkStatus(iface.Name, adminDown[iface.Name], links)
		status = append(status, &netboxtool.NBInterface{
			Name:               iface.Name,
			Description:        iface.Description,
			Type:               iface.Type,
			InterfaceStatus:    admin,
			LineProtocolStatus: oper,
		})
	}
	return status, nil
}

func (driver *FortiOSDriver) GetDeviceConfig() (*DeviceConfig, error) {
	cfg, err := driver.config()
	if err != nil {
		return nil, err
	}
	if out, err := driver.run("diagnose ip address list"); err == nil && !fortiosCLIFailed(out) {
		if addrs, ok := parseFortiOSIPv4List(out); ok {
			fortiosReplaceFamily(cfg, addrs, false)
		}
	}
	if out, err := driver.run("diagnose ipv6 address list"); err == nil && !fortiosCLIFailed(out) {
		if addrs, ok := parseFortiOSIPv6List(out); ok {
			fortiosReplaceFamily(cfg, addrs, true)
		}
	}
	return cfg, nil
}

func (driver *FortiOSDriver) config() (*DeviceConfig, error) {
	cfg, _, err := driver.load()
	return cfg, err
}

func (driver *FortiOSDriver) load() (*DeviceConfig, map[string]bool, error) {
	out, err := driver.run("show system interface")
	if err != nil {
		return nil, nil, err
	}
	if fortiosCLIFailed(out) {
		return nil, nil, errors.New(strings.TrimSpace(out))
	}
	return parseFortiOSInterfaces(out)
}

// GetNeighbors reads LLDP over SSH. A MAC, network-address, or
// agent-circuit port id is dropped. Members of one aggregate that learned
// the same remote system and port are returned once, on the aggregate.
// An empty neighbor list is success. SNMP is not used.
func (driver *FortiOSDriver) GetNeighbors() ([]*Neighbor, error) {
	cfg, err := driver.config()
	if err != nil {
		return nil, err
	}
	indexToName := map[int]string{}
	if out, nerr := driver.run("diagnose netlink interface list"); nerr == nil && !fortiosCLIFailed(out) {
		for _, link := range parseFortiOSNetlink(out) {
			if link.Index > 0 {
				indexToName[link.Index] = link.Name
			}
		}
	}
	out, err := driver.lldpOutput()
	if err != nil {
		return nil, err
	}
	neighbors := parseFortiOSLLDP(out, indexToName)
	return fortiosCollapseNeighbors(neighbors, fortiosMemberOf(cfg)), nil
}

func (driver *FortiOSDriver) lldpOutput() (string, error) {
	var last error
	for _, cmd := range fortiosLLDPCommands {
		out, err := driver.run(cmd)
		if err != nil {
			last = err
			continue
		}
		if fortiosCLIFailed(out) {
			last = errors.New(strings.TrimSpace(out))
			continue
		}
		return out, nil
	}
	if last == nil {
		last = errors.New("fortios: no LLDP command succeeded")
	}
	return "", last
}

func fortiosPaged(out string) bool {
	return fortiosRePagerLine.MatchString(out) || fortiosEndsWithPager([]byte(out))
}

// fortiosReadPaging reads a FortiOS exec channel. When the CLI stops on a
// line that is only --More--, it writes one space and drops that line.
// The erase sequence FortiOS sends after the space (backspace, backspace
// plus space, carriage return, or CSI K) is discarded so it cannot eat
// the previous line. A description that merely contains those characters
// is kept.
func fortiosReadPaging(stdin io.Writer, stdout io.Reader) (string, error) {
	var raw bytes.Buffer
	buf := make([]byte, 4096)
	pendingErase := false
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if pendingErase {
				skip := fortiosPagerEraseLen(chunk)
				chunk = chunk[skip:]
				if skip == 0 || len(chunk) > 0 {
					pendingErase = false
				}
			}
			raw.Write(chunk)
			for fortiosEndsWithPager(raw.Bytes()) {
				fortiosStripPager(&raw)
				pendingErase = true
				if _, werr := stdin.Write([]byte{' '}); werr != nil {
					return fortiosCleanPagerText(raw.String()), werr
				}
			}
		}
		if err != nil {
			text := fortiosCleanPagerText(raw.String())
			if errors.Is(err, io.EOF) {
				return text, nil
			}
			return text, err
		}
	}
}

func fortiosEndsWithPager(b []byte) bool {
	s := strings.TrimRight(string(b), " \t")
	s = strings.TrimRight(s, "\r")
	s = strings.TrimRight(s, " \t")
	i := strings.LastIndex(s, "--More--")
	if i < 0 || i+len("--More--") != len(s) {
		return false
	}
	if i == 0 {
		return true
	}
	prev := s[i-1]
	return prev == '\n' || prev == '\r'
}

func fortiosStripPager(buf *bytes.Buffer) {
	s := strings.TrimRight(buf.String(), " \t\r")
	i := strings.LastIndex(s, "--More--")
	if i < 0 {
		return
	}
	buf.Truncate(i)
}

// fortiosPagerEraseLen is how many leading bytes clear a pager prompt
// that was already removed. Spaces are part of the erase only when they
// follow a backspace. A following newline is real output.
func fortiosPagerEraseLen(b []byte) int {
	i := 0
	n := 0
	for i < len(b) && n < 16 {
		if b[i] == '\b' {
			i++
			n++
			if i < len(b) && b[i] == ' ' {
				i++
			}
			continue
		}
		if b[i] == '\r' && (i+1 >= len(b) || b[i+1] != '\n') {
			i++
			continue
		}
		if b[i] == 0x1b && i+1 < len(b) && b[i+1] == '[' {
			j := i + 2
			for j < len(b) && ((b[j] >= '0' && b[j] <= '9') || b[j] == ';') {
				j++
			}
			if j < len(b) && (b[j] == 'K' || b[j] == 'J') {
				i = j + 1
				continue
			}
		}
		break
	}
	return i
}

var fortiosRePagerLine = regexp.MustCompile(`(?m)^--More--[ \t]*\r?$`)

func fortiosCleanPagerText(s string) string {
	s = fortiosRePagerLine.ReplaceAllString(s, "")
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '\b' {
			if len(out) > 0 && out[len(out)-1] != '\n' {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

func fortiosCLIFailed(out string) bool {
	low := strings.ToLower(out)
	return strings.Contains(low, "unknown action") ||
		strings.Contains(low, "command fail") ||
		strings.Contains(low, "command parse error")
}

var (
	fortiosReVersion = regexp.MustCompile(`(?m)^Version:\s+(\S+)\s+(.+)$`)
	fortiosReSerial  = regexp.MustCompile(`(?m)^Serial-Number:\s+(\S+)`)
)

func parseFortiOSVersion(out string) *VersionModel {
	ver := &VersionModel{}
	if m := fortiosReVersion.FindStringSubmatch(out); m != nil {
		ver.ModelName = m[1]
		ver.Version = strings.TrimSpace(m[2])
	}
	if m := fortiosReSerial.FindStringSubmatch(out); m != nil {
		ver.SerialNumber = m[1]
	}
	return ver
}

// fortiosDraft is one interface while show system interface is walked.
type fortiosDraft struct {
	name        string
	typ         string
	vdom        string
	vrf         int
	alias       string
	description string
	parent      string
	vlanID      string
	members     []string
	addrs       []netip.Prefix
	adminDown   bool
}

type fortiosFrame struct {
	kind string
}

func parseFortiOSInterfaces(text string) (*DeviceConfig, map[string]bool, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if fortiosPaged(text) {
		return nil, nil, errFortiOSPaged
	}
	if !strings.Contains(text, "config system interface") {
		return nil, nil, errors.New("fortios: show system interface returned no interface configuration")
	}
	stack := []fortiosFrame{{kind: "root"}}
	var cur *fortiosDraft
	var drafts []*fortiosDraft
	finish := func() {
		if cur == nil {
			return
		}
		drafts = append(drafts, cur)
		cur = nil
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		top := stack[len(stack)-1].kind
		switch {
		case strings.HasPrefix(line, "config "):
			stack = append(stack, fortiosFrame{kind: fortiosConfigKind(top, line)})
		case line == "end":
			if len(stack) <= 1 {
				continue
			}
			// edit is closed by next. end closes the config block that
			// contains it. A missing next still keeps the interface.
			if top == "iface" {
				finish()
			}
			stack = stack[:len(stack)-1]
		case line == "next":
			if top == "iface" || top == "secip" {
				if top == "iface" {
					finish()
				}
				stack = stack[:len(stack)-1]
			}
		case strings.HasPrefix(line, "edit "):
			name := fortiosEditName(line)
			switch top {
			case "sysif":
				finish()
				cur = &fortiosDraft{name: name}
				stack = append(stack, fortiosFrame{kind: "iface"})
			case "member":
				if cur != nil && name != "" {
					cur.members = append(cur.members, name)
				}
			case "sec":
				stack = append(stack, fortiosFrame{kind: "secip"})
			case "ip6extra":
				if cur != nil {
					if p, ok := fortiosPrefix(name, ""); ok {
						fortiosAddAddr(cur, p)
					}
				}
			}
		case strings.HasPrefix(line, "set ") && cur != nil:
			fortiosApplySet(cur, top, line)
		}
	}
	finish()
	cfg, adminDown := fortiosDraftsToConfig(drafts)
	return cfg, adminDown, nil
}

func fortiosConfigKind(parent, line string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "config "))
	switch parent {
	case "root":
		if rest == "system interface" {
			return "sysif"
		}
	case "iface":
		switch rest {
		case "member":
			return "member"
		case "secondaryip":
			return "sec"
		case "ipv6":
			return "ipv6"
		}
	case "ipv6":
		if rest == "ip6-extra-addr" {
			return "ip6extra"
		}
	}
	return "skip"
}

func fortiosEditName(line string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "edit "))
	toks := fortiosTokens(rest)
	if len(toks) == 0 {
		return ""
	}
	return toks[0]
}

func fortiosApplySet(cur *fortiosDraft, frame, line string) {
	toks := fortiosTokens(strings.TrimSpace(strings.TrimPrefix(line, "set ")))
	if len(toks) == 0 {
		return
	}
	key, args := toks[0], toks[1:]
	switch frame {
	case "iface":
		switch key {
		case "vdom":
			if len(args) > 0 {
				cur.vdom = args[0]
			}
		case "vrf":
			if len(args) > 0 {
				if n, err := strconv.Atoi(args[0]); err == nil && n >= 0 {
					cur.vrf = n
				}
			}
		case "type":
			if len(args) > 0 {
				cur.typ = args[0]
			}
		case "alias":
			if len(args) > 0 {
				cur.alias = args[0]
			}
		case "description":
			if len(args) > 0 {
				cur.description = args[0]
			}
		case "interface":
			if len(args) > 0 {
				cur.parent = args[0]
			}
		case "vlanid":
			if len(args) > 0 {
				cur.vlanID = args[0]
			}
		case "status":
			if len(args) > 0 && (args[0] == "down" || args[0] == "disable") {
				cur.adminDown = true
			}
		case "ip":
			if p, ok := fortiosPrefixArgs(args); ok {
				fortiosAddAddr(cur, p)
			}
		case "member":
			cur.members = append(cur.members, args...)
		}
	case "secip":
		if key == "ip" {
			if p, ok := fortiosPrefixArgs(args); ok {
				fortiosAddAddr(cur, p)
			}
		}
	case "ipv6":
		if key == "ip6-address" {
			if p, ok := fortiosPrefixArgs(args); ok {
				fortiosAddAddr(cur, p)
			}
		}
	}
}

func fortiosPrefixArgs(args []string) (netip.Prefix, bool) {
	if len(args) == 0 {
		return netip.Prefix{}, false
	}
	if len(args) == 1 {
		return fortiosPrefix(args[0], "")
	}
	return fortiosPrefix(args[0], args[1])
}

func fortiosAddAddr(cur *fortiosDraft, p netip.Prefix) {
	for _, have := range cur.addrs {
		if have == p {
			return
		}
	}
	cur.addrs = append(cur.addrs, p)
}

func fortiosDraftsToConfig(drafts []*fortiosDraft) (*DeviceConfig, map[string]bool) {
	cfg := NewDeviceConfig()
	adminDown := map[string]bool{}
	memberOf := map[string]string{}
	for _, d := range drafts {
		if d.name == "" || !fortiosIsLAG(d.typ, d.members) {
			continue
		}
		for _, m := range d.members {
			if m != "" && m != d.name {
				memberOf[m] = d.name
			}
		}
	}
	for _, d := range drafts {
		if d.name == "" {
			continue
		}
		desc := fortiosText(d.description)
		if desc == "" {
			desc = fortiosText(d.alias)
		}
		vrf := fortiosVRF(d.vdom, d.vrf)
		iface := &Interface{
			Name:        d.name,
			Description: desc,
			Type:        fortiosIfaceType(d),
			VRF:         vrf,
			VlanID:      d.vlanID,
			Parent:      d.parent,
			LagKnown:    true,
			IPAddresses: make([]InterfaceAddress, 0, len(d.addrs)),
		}
		if lag := memberOf[d.name]; lag != "" {
			iface.Lag = lag
		}
		if d.adminDown {
			adminDown[d.name] = true
		}
		for _, p := range d.addrs {
			iface.IPAddresses = append(iface.IPAddresses, InterfaceAddress{Address: p, VRF: vrf})
		}
		cfg.AddInterface(iface)
		if vrf != "" {
			row := cfg.VRFs[vrf]
			if row == nil {
				row = &VRF{Name: vrf}
				cfg.VRFs[vrf] = row
			}
			row.Interfaces = append(row.Interfaces, iface.Name)
		}
	}
	return cfg, adminDown
}

func fortiosIsLAG(typ string, members []string) bool {
	switch strings.ToLower(typ) {
	case "aggregate", "redundant":
		return true
	case "":
		return len(members) > 0
	default:
		return false
	}
}

func fortiosIfaceType(d *fortiosDraft) string {
	if d.vlanID != "" || strings.EqualFold(d.typ, "vlan") || strings.EqualFold(d.typ, "emac-vlan") {
		return "virtual"
	}
	if fortiosIsLAG(d.typ, d.members) {
		return "lag"
	}
	switch strings.ToLower(d.typ) {
	case "", "physical":
		return "other"
	default:
		return "virtual"
	}
}

// fortiosVRF is the NetBox VRF. The root VDOM is global. A non-zero
// FortiOS VRF id is its own table inside that VDOM.
func fortiosVRF(vdom string, vrfID int) string {
	vdom = strings.TrimSpace(vdom)
	if strings.EqualFold(vdom, "root") {
		vdom = ""
	}
	if vrfID == 0 {
		return vdom
	}
	id := "vrf" + strconv.Itoa(vrfID)
	if vdom == "" {
		return id
	}
	return vdom + ":" + id
}

func fortiosText(s string) string {
	s = strings.TrimSpace(s)
	if s == "(null)" {
		return ""
	}
	return s
}

func fortiosPrefix(addr, mask string) (netip.Prefix, bool) {
	addr = strings.TrimSpace(addr)
	mask = strings.TrimSpace(mask)
	if addr == "" {
		return netip.Prefix{}, false
	}
	if mask == "" {
		if strings.Contains(addr, "/") {
			p, err := netip.ParsePrefix(addr)
			if err != nil || !fortiosUsable(p.Addr()) {
				return netip.Prefix{}, false
			}
			return p, true
		}
		return netip.Prefix{}, false
	}
	if !strings.Contains(mask, ".") && !strings.Contains(mask, ":") {
		ip, err := netip.ParseAddr(addr)
		if err != nil || !fortiosUsable(ip) {
			return netip.Prefix{}, false
		}
		bits, err := strconv.Atoi(mask)
		if err != nil || bits < 0 || bits > ip.BitLen() {
			return netip.Prefix{}, false
		}
		return netip.PrefixFrom(ip, bits), true
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil || !fortiosUsable(ip) {
		return netip.Prefix{}, false
	}
	m, err := netip.ParseAddr(mask)
	if err != nil || m.BitLen() != ip.BitLen() {
		return netip.Prefix{}, false
	}
	ones, ok := fortiosMaskOnes(m)
	if !ok {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(ip, ones), true
}

func fortiosUsable(ip netip.Addr) bool {
	return ip.IsValid() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}

func fortiosMaskOnes(m netip.Addr) (int, bool) {
	ones := 0
	seenZero := false
	for _, by := range m.AsSlice() {
		for bit := 7; bit >= 0; bit-- {
			if by&(1<<uint(bit)) != 0 {
				if seenZero {
					return 0, false
				}
				ones++
			} else {
				seenZero = true
			}
		}
	}
	return ones, true
}

func fortiosTokens(s string) []string {
	var out []string
	var b strings.Builder
	inQ := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ {
			if c == '"' {
				inQ = false
				continue
			}
			b.WriteByte(c)
			continue
		}
		if c == '"' {
			inQ = true
			continue
		}
		if c == ' ' || c == '\t' {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			continue
		}
		b.WriteByte(c)
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

var fortiosReIPv4 = regexp.MustCompile(`IP=([^->\s]+)->[^/\s]+/(\S+)\s+.*?devname=(\S+)`)

func parseFortiOSIPv4List(text string) (map[string][]netip.Prefix, bool) {
	matches := fortiosReIPv4.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil, false
	}
	out := map[string][]netip.Prefix{}
	for _, m := range matches {
		p, ok := fortiosPrefix(m[1], m[2])
		if !ok {
			continue
		}
		out[m[3]] = append(out[m[3]], p)
	}
	return out, true
}

var fortiosReDev = regexp.MustCompile(`devname=(\S+)`)
var fortiosReAddr = regexp.MustCompile(`addr=(\S+)`)
var fortiosRePref = regexp.MustCompile(`prefix=(\d+)`)

func parseFortiOSIPv6List(text string) (map[string][]netip.Prefix, bool) {
	out := map[string][]netip.Prefix{}
	found := false
	for _, line := range strings.Split(text, "\n") {
		dev := fortiosReDev.FindStringSubmatch(line)
		addr := fortiosReAddr.FindStringSubmatch(line)
		if dev == nil || addr == nil {
			continue
		}
		found = true
		raw, mask := addr[1], ""
		if !strings.Contains(raw, "/") {
			if pref := fortiosRePref.FindStringSubmatch(line); pref != nil {
				mask = pref[1]
			}
		}
		p, ok := fortiosPrefix(raw, mask)
		if !ok {
			continue
		}
		out[dev[1]] = append(out[dev[1]], p)
	}
	if !found {
		return nil, false
	}
	return out, true
}

func fortiosReplaceFamily(cfg *DeviceConfig, byName map[string][]netip.Prefix, v6 bool) {
	for _, iface := range cfg.Interfaces {
		kept := iface.IPAddresses[:0]
		for _, a := range iface.IPAddresses {
			if a.Address.Addr().Is6() == v6 {
				continue
			}
			kept = append(kept, a)
		}
		iface.IPAddresses = kept
		for _, p := range byName[iface.Name] {
			iface.IPAddresses = append(iface.IPAddresses, InterfaceAddress{Address: p, VRF: iface.VRF})
		}
	}
}

type fortiosLink struct {
	Name    string
	Index   int
	Master  int
	Flags   string
	hasFlag bool
}

var fortiosReIf = regexp.MustCompile(`if=(\S+).*?\bindex=(\d+).*?\bmaster=(\d+)`)

func parseFortiOSNetlink(text string) map[string]fortiosLink {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	out := map[string]fortiosLink{}
	var cur string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if m := fortiosReIf.FindStringSubmatch(line); m != nil {
			idx, _ := strconv.Atoi(m[2])
			master, _ := strconv.Atoi(m[3])
			link := fortiosLink{Name: m[1], Index: idx, Master: master}
			if i := strings.Index(line, "flags="); i >= 0 {
				link.Flags = strings.TrimSpace(line[i+len("flags="):])
				link.hasFlag = true
			}
			out[link.Name] = link
			cur = link.Name
			continue
		}
		if cur == "" {
			continue
		}
		if i := strings.Index(line, "flags="); i >= 0 {
			link := out[cur]
			link.Flags = strings.TrimSpace(line[i+len("flags="):])
			link.hasFlag = true
			out[cur] = link
		}
	}
	return out
}

func fortiosLinkStatus(name string, adminDown bool, links map[string]fortiosLink) (admin, oper string) {
	admin = "UP"
	if adminDown {
		admin = "DOWN"
	}
	link, ok := links[name]
	if !ok || !link.hasFlag {
		return admin, admin
	}
	up := fortiosHasFlag(link.Flags, "up")
	run := fortiosHasFlag(link.Flags, "run")
	if !up {
		admin = "DOWN"
	}
	oper = "DOWN"
	if run {
		oper = "UP"
	}
	return admin, oper
}

func fortiosHasFlag(flags, want string) bool {
	for _, w := range strings.Fields(flags) {
		if w == want {
			return true
		}
	}
	return false
}

type fortiosNeighborDraft struct {
	portTxt   string
	portIndex string
	chassis   string
	portType  string
	portTxtTy string
	portData  string
	system    string
	seen      bool
}

var (
	fortiosReDetail = regexp.MustCompile(`^\s*(?:lldprx\.neighbor\.)?(\d+)[\s.]([A-Za-z0-9_.-]+):\s*(.*)$`)
	fortiosReSumNew = regexp.MustCompile(`^\s*\d+\s+port\s+'([^']+)'\s+(\d+)\s+mac\s+\S+\s+chassis\s+(\S+)\s+port\s+(?:'([^']*)'|(\S+))\s+system\s+'([^']*)'`)
	fortiosReSumOld = regexp.MustCompile(`^\s*\d+\s+port\s+(\d+)\s+mac\s+\S+\s+chassis\s+(\S+)\s+port\s+(?:'([^']*)'|(\S+))\s+system\s+'([^']*)'`)
	fortiosReMAC    = regexp.MustCompile(`(?i)^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)
)

func parseFortiOSLLDP(text string, indexToName map[int]string) []*Neighbor {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if fortiosLLDPIsDetails(text) {
		return fortiosLLDPDetails(text, indexToName)
	}
	return fortiosLLDPSummary(text, indexToName)
}

func fortiosLLDPIsDetails(text string) bool {
	return strings.Contains(text, "port.id.data:") ||
		strings.Contains(text, "port.txt:") ||
		strings.Contains(text, "lldprx.neighbor.")
}

func fortiosLLDPDetails(text string, indexToName map[int]string) []*Neighbor {
	rows := map[int]*fortiosNeighborDraft{}
	var order []int
	for _, line := range strings.Split(text, "\n") {
		m := fortiosReDetail.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		id, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		row := rows[id]
		if row == nil {
			row = &fortiosNeighborDraft{}
			rows[id] = row
			order = append(order, id)
		}
		row.seen = true
		val := strings.TrimSpace(m[3])
		switch m[2] {
		case "port.txt":
			row.portTxt = val
		case "port.index":
			row.portIndex = val
		case "chassis.data":
			row.chassis = val
		case "port.id.type":
			row.portType = val
		case "port.id.type.txt":
			row.portTxtTy = val
		case "port.id.data":
			row.portData = val
		case "system.name.data":
			row.system = val
		}
	}
	var out []*Neighbor
	for _, id := range order {
		row := rows[id]
		if !fortiosKeepPort(row.portType, row.portTxtTy, row.portData) {
			continue
		}
		local := row.portTxt
		if local == "" && row.portIndex != "" {
			if idx, err := strconv.Atoi(row.portIndex); err == nil {
				local = indexToName[idx]
			}
		}
		if local == "" || row.portData == "" || row.system == "" {
			continue
		}
		out = append(out, &Neighbor{
			LocalInterface:  local,
			SystemID:        row.chassis,
			RemoteName:      row.system,
			RemoteInterface: row.portData,
		})
	}
	return out
}

func fortiosKeepPort(typeNum, typeTxt, data string) bool {
	switch strings.ToLower(strings.TrimSpace(typeTxt)) {
	case "interface-name", "interface-alias", "local", "ifname", "ifalias":
		return true
	case "mac", "mac-address", "interface-mac", "network-address", "agent-circuit-id":
		return false
	}
	switch strings.TrimSpace(typeNum) {
	case "1", "5", "7":
		return true
	case "3", "4":
		return false
	}
	if data == "" {
		return false
	}
	return !fortiosReMAC.MatchString(data)
}

func fortiosLLDPSummary(text string, indexToName map[int]string) []*Neighbor {
	var out []*Neighbor
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := fortiosReSumNew.FindStringSubmatch(line); m != nil {
			remote := m[4]
			if remote == "" {
				remote = m[5]
			}
			if n, ok := fortiosSummaryNeighbor(m[1], remote, m[6], m[3]); ok {
				out = append(out, n)
			}
			continue
		}
		if m := fortiosReSumOld.FindStringSubmatch(line); m != nil {
			idx, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			local := indexToName[idx]
			remote := m[3]
			if remote == "" {
				remote = m[4]
			}
			if n, ok := fortiosSummaryNeighbor(local, remote, m[5], m[2]); ok {
				out = append(out, n)
			}
		}
	}
	return out
}

func fortiosSummaryNeighbor(local, remote, system, chassis string) (*Neighbor, bool) {
	remote = strings.TrimSpace(remote)
	system = strings.TrimSpace(system)
	if local == "" || remote == "" || system == "" || fortiosReMAC.MatchString(remote) {
		return nil, false
	}
	return &Neighbor{
		LocalInterface:  local,
		SystemID:        chassis,
		RemoteName:      system,
		RemoteInterface: remote,
	}, true
}

func fortiosMemberOf(cfg *DeviceConfig) map[string]string {
	out := map[string]string{}
	if cfg == nil {
		return out
	}
	for _, iface := range cfg.Interfaces {
		if iface.Lag != "" {
			out[iface.Name] = iface.Lag
		}
	}
	return out
}

// fortiosCollapseNeighbors turns member-port LLDP into one neighbor on the
// aggregate when every local port in the group belongs to that aggregate
// and there is more than one of them. A single member stays on that member.
// The LLDP aggregation port field is an ifIndex, not an interface name, so
// it is not used as RemoteInterface.
func fortiosCollapseNeighbors(ns []*Neighbor, memberOf map[string]string) []*Neighbor {
	ns = fortiosDedupeNeighbors(ns)
	type group struct {
		items []*Neighbor
	}
	order := []string{}
	groups := map[string]*group{}
	for _, n := range ns {
		if n == nil {
			continue
		}
		k := strings.ToLower(n.RemoteName) + "\x00" + n.RemoteInterface + "\x00" + strings.ToLower(n.SystemID)
		g := groups[k]
		if g == nil {
			g = &group{}
			groups[k] = g
			order = append(order, k)
		}
		g.items = append(g.items, n)
	}
	var out []*Neighbor
	for _, k := range order {
		g := groups[k]
		if n, ok := fortiosCollapseGroup(g.items, memberOf); ok {
			out = append(out, n)
			continue
		}
		out = append(out, g.items...)
	}
	return out
}

func fortiosCollapseGroup(items []*Neighbor, memberOf map[string]string) (*Neighbor, bool) {
	if len(items) < 2 {
		return nil, false
	}
	lag := ""
	locals := map[string]struct{}{}
	for _, n := range items {
		name, ok := fortiosLAGOf(n.LocalInterface, memberOf)
		if !ok || (lag != "" && name != lag) {
			return nil, false
		}
		lag = name
		locals[n.LocalInterface] = struct{}{}
	}
	if lag == "" || len(locals) < 2 {
		return nil, false
	}
	src := items[0]
	return &Neighbor{
		LocalInterface:  lag,
		SystemID:        src.SystemID,
		RemoteName:      src.RemoteName,
		RemoteInterface: src.RemoteInterface,
	}, true
}

func fortiosLAGOf(local string, memberOf map[string]string) (string, bool) {
	if lag, ok := memberOf[local]; ok && lag != "" {
		return lag, true
	}
	for _, lag := range memberOf {
		if lag == local {
			return local, true
		}
	}
	return "", false
}

func fortiosDedupeNeighbors(ns []*Neighbor) []*Neighbor {
	seen := map[string]bool{}
	var out []*Neighbor
	for _, n := range ns {
		if n == nil {
			continue
		}
		k := n.LocalInterface + "\x00" + strings.ToLower(n.RemoteName) + "\x00" + n.RemoteInterface + "\x00" + strings.ToLower(n.SystemID)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, n)
	}
	return out
}
