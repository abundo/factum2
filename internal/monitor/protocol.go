package monitor

// Collector protocol compatibility (ADR-08). Lab collectors still poll via
// Postgres assignments; the version is recorded on heartbeat so operators
// can refuse mixed major windows during upgrades. Bump ProtocolVersion when
// assignment/lease/observation semantics change incompatibly.
const (
	ProtocolVersion        = 1
	MinCompatibleProtocol  = 1
	ProtocolCompatWindowMsg = "monitor and collector must share ProtocolVersion within [MinCompatibleProtocol, ProtocolVersion]; upgrade both before enabling new features"
)

// ProtocolCompatible reports whether a peer protocol major is acceptable.
func ProtocolCompatible(peer int) bool {
	return peer >= MinCompatibleProtocol && peer <= ProtocolVersion
}
