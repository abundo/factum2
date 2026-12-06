package peering

// View models for the shipped Jet objects. Apply builds these after it
// has already rejected a bad prefix, an empty permit set, or an IX edge ACL.
// The templates only range over the fields below.

// PrefixEntry is one line of a prefix-list. Seq is the number the router
// will see. GE and LE of 0 omit ge/le.
type PrefixEntry struct {
	Seq    int
	Action string
	Prefix string
	GE     int
	LE     int
}

// PrefixList is the peering-prefix-list view.
type PrefixList struct {
	Name    string
	Family  string
	Entries []PrefixEntry
}

// RouteMapClause is one route-map block. An empty MatchPrefixList omits
// the match line. Family selects ip or ipv6 on that match.
type RouteMapClause struct {
	Action          string
	Seq             int
	Family          string
	MatchPrefixList string
}

// RouteMap is the peering-route-map view.
type RouteMap struct {
	Name    string
	Family  string
	Clauses []RouteMapClause
}

// ACLSource is one customer source prefix on an edge ACL.
type ACLSource struct {
	Source string
}

// EdgeACL is the peering-edge-acl view. The shipped template does not
// bind the list to an interface.
type EdgeACL struct {
	Name      string
	Family    string
	Endpoint  string
	Interface string
	Sources   []ACLSource
}

// BGPGroup is one peer group inside router bgp.
type BGPGroup struct {
	Name            string
	RemoteAS        int64
	MD5             string
	MaxPrefix       int
	LocalAS         int64
	GTSM            bool
	BFD             bool
	BFDTimers       string
	GracefulRestart bool
}

// BGPNeighbor is one neighbor inside router bgp. MD5 is set only when
// this neighbor owns the secret. An inherited group secret stays empty
// here so the template does not print it twice.
type BGPNeighbor struct {
	ID              string
	Group           string
	RemoteAS        int64
	MD5             string
	MaxPrefix       int
	LocalAS         int64
	GTSM            bool
	BFD             bool
	GracefulRestart bool
}

// BGPDeleted is one neighbor this push removes.
type BGPDeleted struct {
	ID string
}

// BGPPlan is the peering-bgp view. VRF is carried so an operator can
// reference it. The shipped template does not enter a VRF.
type BGPPlan struct {
	ProcessASN       int64
	VRF              string
	Groups           []BGPGroup
	Neighbors        []BGPNeighbor
	DeletedNeighbors []BGPDeleted
}
