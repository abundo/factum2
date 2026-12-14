package drivers

// Hierarchical (indentation-based) config parsing, à la
// https://github.com/aerogo/codetree/blob/master/CodeTree.go

// https://github.com/nleiva/xrgrpc?tab=readme-ov-file

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/factum"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/util"
)

// validateDriverParam checks the credentials every driver constructor
// requires, so each NewXxxDriver doesn't repeat the same two checks.
func validateDriverParam(p DriverParam) error {
	if p.Username == "" {
		return errors.New("missing username")
	}
	if p.Password == "" {
		return errors.New("missing password")
	}
	return nil
}

// setInterfaceDescription is every driver's SetInterfaceDescription: wrap
// the single interface into a one-element SetInterfaceDescriptions call.
func setInterfaceDescription(setMany func([]string, []*netboxtool.NBInterface) error, intf *netboxtool.NBInterface) error {
	return setMany([]string{intf.Name}, []*netboxtool.NBInterface{intf})
}

// checkNamesMatchInterfaces validates that a SetInterfaceDescriptions call's
// two parallel slices have the same length, which every driver requires
// before turning them into per-interface edits.
func checkNamesMatchInterfaces(name []string, intf []*netboxtool.NBInterface) error {
	if len(name) != len(intf) {
		return errors.New("number of interface names and descriptions must be same")
	}
	return nil
}

// checkNamesMatchVLANConfigs is checkNamesMatchInterfaces' counterpart for
// SetInterfaceVLANs.
func checkNamesMatchVLANConfigs(name []string, params []*VLANConfig) error {
	if len(name) != len(params) {
		return errors.New("number of interface names and vlan configs must be same")
	}
	return nil
}

type DriverClient interface {
	Exec(cmd string) (*ExecModel, error)
	RunningConfigGet(json bool) (*RunningConfigModel, error)
	RunningConfigSave() error
	GetInterfacesStatus() ([]*netboxtool.NBInterface, error)
	SetInterfaceDescription(intf *netboxtool.NBInterface) error
	SetInterfaceDescriptions(name []string, intf []*netboxtool.NBInterface) error
	// SetInterfaceVLANs pushes switchport/VLAN config to a set of interfaces
	// - only implemented for global-VLAN platforms (EOS, VRP, Cisco SMB);
	// every other platform returns an error, since they have no per-interface
	// global VLAN concept (see Interface.SwitchportMode's doc comment).
	SetInterfaceVLANs(name []string, params []*VLANConfig) error
	Version() (*VersionModel, error)

	// GetDeviceConfig fetches and parses the device's running config into
	// interfaces/VRFs/pseudowires/ELINE/ELAN/L3VPN, for internal/device-sync
	// to compare against Netbox.
	GetDeviceConfig() (*DeviceConfig, error)
	// GetNeighbors returns the device's LLDP-discovered neighbors.
	// EOS uses eAPI. Open ROADM uses its YANG external-link list. Linux
	// runs lldpcli over SSH and falls back to LLDP-MIB when that fails
	// and a community is set. FortiOS runs diagnose lldprx (FortiOS
	// 7.6.3+: diagnose lldp rx) over SSH. The other platforms, including
	// iBOS, read IEEE LLDP-MIB over SNMPv2c (DriverParam.SNMPCommunities).
	GetNeighbors() ([]*Neighbor, error)
}

// ExternalInventory marks a platform whose interfaces, addresses, VRFs,
// and services belong to another system. device-sync still reads LLDP
// and writes cables. It does not add, change, or delete that inventory.
// iBOS implements this: BECS owns the element.
type ExternalInventory interface {
	ExternalInventory()
}

// RunningConfigCommitter writes commands inside a configuration
// transaction. enter is the mode path from configure root, for example
// "router bgp 6782" then "address-family ipv4". commands are the changes
// for that context and do not repeat enter. EOS implements this with a
// configure session. Platforms without a transaction return an error.
type RunningConfigCommitter interface {
	CommitRunningContext(enter []string, commands []string, comment string) error
}

// DriverFactory builds a DriverClient for one platform.
type DriverFactory func(DriverParam) (DriverClient, error)

// SupportedPlatforms are the Netbox platform names (lower-cased) NewDriver
// can build a driver for, exported so callers like internal/device-sync can
// filter devices by platform up front rather than failing per-device. Each
// driver registers itself here via registerDriver in its own file's init(),
// so adding a platform never requires touching this file.
var SupportedPlatforms = map[string]DriverFactory{}

// registerDriver adds a platform's factory to SupportedPlatforms. Called
// from each driver's init(); panics on a duplicate platform since that can
// only mean a copy-paste mistake at build time, never a runtime condition.
func registerDriver(platform string, factory DriverFactory) {
	if _, exists := SupportedPlatforms[platform]; exists {
		panic("drivers: duplicate registration for platform " + platform)
	}
	SupportedPlatforms[platform] = factory
}

// interfaceNameExpanders turns an LLDP port id into the interface name that
// platform stores. A driver registers one in its init when show lldp (or
// the neighbor's own advertisement) uses a shorter token than running-config.
// Platforms that already advertise the stored name register nothing.
var interfaceNameExpanders = map[string]func(string) string{}

func registerInterfaceNames(platform string, expand func(string) string) {
	if _, exists := interfaceNameExpanders[platform]; exists {
		panic("drivers: duplicate interface names for platform " + platform)
	}
	interfaceNameExpanders[platform] = expand
}

// ExpandInterfaceName returns the stored interface name for an LLDP port id
// on platform. Unknown platforms, and names that are already stored form,
// come back unchanged.
func ExpandInterfaceName(platform, name string) string {
	expand, ok := interfaceNameExpanders[strings.ToLower(strings.TrimSpace(platform))]
	if !ok || expand == nil {
		return name
	}
	return expand(name)
}

type MyDevice struct {
	Id           int
	Name         string
	Manufacturer string
	DeviceType   string
	Platform     string
}

// Parameters needed to create a device instance
type DriverParam struct {
	Name     string // name on device
	Port     string
	Username string
	Password string
	Platform string
	// SNMPCommunities is the SNMPv2c community list tried, in order, when
	// GetNeighbors reads LLDP-MIB. EOS, Open ROADM, and FortiOS ignore it.
	// Empty makes that read fail.
	SNMPCommunities []string
	actor           string // audit label; set via WithActor, empty is fine
}

// WithActor returns a copy of p with the SSH session actor set. The field
// is unexported so JSON/constructors are not required to supply it.
func WithActor(p DriverParam, name string) DriverParam {
	p.actor = name
	return p
}

// DeviceFQDN returns name as-is if it already looks like an FQDN (contains a
// dot); otherwise it appends defaultDomain, since drivers dial the device
// over the network and need a resolvable name while factum/Netbox device
// names are often stored as short hostnames.
func DeviceFQDN(name string, defaultDomain string) string {
	if strings.Contains(name, ".") || defaultDomain == "" {
		return name
	}
	return name + "." + defaultDomain
}

// NetconfDialPort is the TCP port a NETCONF driver should dial. port is
// the device's NetBox config-context value (netconf.port). An unset or
// invalid port, and any platform that does not speak NETCONF, returns ""
// so the dial stays on 830 and an SSH session stays on 22.
func NetconfDialPort(platform string, port int) string {
	if port < 1 || port > 65535 {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "openroadm", "eos", "ios-xr", "sros", "sros-md":
		return strconv.Itoa(port)
	default:
		return ""
	}
}

// commitCommentMax is a conservative length for `commit comment ...` text.
// Nokia MD-CLI comments are historically 80 characters; EOS and XR allow
// more, so 80 is the common floor.
const commitCommentMax = 80

// sanitizeCommitComment collapses whitespace and strips quotes/control
// characters that would break `commit comment "..."` (EOS/SR OS) or
// unquoted `commit comment ...` (IOS-XR). Empty after sanitizing means
// the caller should emit a bare "commit".
func sanitizeCommitComment(comment string) string {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(comment))
	for _, r := range comment {
		switch {
		case r == '"' || r == '\'' || r == '\\' || r == ';' || r == '|':
			b.WriteByte(' ')
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len(out) > commitCommentMax {
		out = strings.TrimSpace(out[:commitCommentMax])
	}
	return out
}

// CommitCLI is the last command of a candidate-session apply. Platforms
// that support a commit comment (EOS, SR OS, IOS-XR) get
// `commit comment "..."` (quoted=true) or `commit comment ...`
// (quoted=false, XR) when comment is non-empty; otherwise a bare "commit".
func CommitCLI(comment string, quoted bool) string {
	comment = sanitizeCommitComment(comment)
	if comment == "" {
		return "commit"
	}
	if quoted {
		return `commit comment "` + comment + `"`
	}
	return "commit comment " + comment
}

// NewDriverName builds a driver for the device called name, looking up
// everything it needs over the primary's REST API rather than from Postgres:
// the device itself (GET /api/device/name/:name, for its platform) and
// util.CommonConfig (GET /api/common-config, for the default domain used to
// turn a short device name into something resolvable). That's what lets
// factum2-driver-cli run on a host that can reach the devices but has no
// database access - the same remote-config pattern the DNS/Icinga/LibreNMS/
// Oxidized tools use, see internal/util.FetchRemoteConfig.
func NewDriverName(factumConfig *util.ConfigFactum, name string, username string, password string) (DriverClient, error) {
	device, err := factum.NewFactumClient(factumConfig).GetDeviceByName(name)
	if err != nil {
		return nil, err
	}
	common, err := util.FetchRemoteConfig[util.CommonConfig](factumConfig, "/api/common-config")
	if err != nil {
		return nil, err
	}
	p := DriverParam{
		Name:     DeviceFQDN(device.Name, common.DefaultDomain),
		Port:     NetconfDialPort(device.Platform, device.NetconfPort),
		Platform: strings.ToLower(device.Platform),
		Username: username,
		Password: password,
	}
	return NewDriver(WithActor(p, os.Getenv("USER")))
}

func NewDriver(deviceParam DriverParam) (DriverClient, error) {
	factory, ok := SupportedPlatforms[deviceParam.Platform]
	if !ok {
		return nil, errors.New("Unknown platform " + deviceParam.Platform)
	}
	return factory(deviceParam)
}
