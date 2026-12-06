package peering

// Shipped CLI object names. The catalog node is the platform. The parent
// folder is the object name, under global/_catalog/peering.
const (
	ObjectPrefixList = "peering-prefix-list"
	ObjectRouteMap   = "peering-route-map"
	ObjectEdgeACL    = "peering-edge-acl"
	ObjectBGP        = "peering-bgp"

	PlatformEOS = "eos"

	featureBody    = "body"
	featureSession = "session"

	// Policy object kinds stored on relationship, IX, group, and session rows.
	// Spoof ACLs use the same token on peering_device_push.
	KindPrefixList = "prefix_list"
	KindRouteMap   = "route_map"
	KindSpoofACL   = "spoof_acl"
)
