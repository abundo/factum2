package peering

import "github.com/abundo/factum2/models"

// PolicyHit is the one object chosen for a direction. An empty Kind means
// none. Apply refuses that later; saving a session does not.
type PolicyHit struct {
	Kind   string
	ID     uint
	Source string
}

// Effective is the resolved session. Null knobs inherit from the group.
// Both multihop columns null resolve to false. A true result is stored
// and is rejected at apply, which is not part of this API.
type Effective struct {
	RemoteASN       *int64
	GTSMHops        *int
	BFDEnabled      *bool
	BFDMinTxMs      *int
	BFDMinRxMs      *int
	BFDMultiplier   *int
	GracefulRestart *bool
	GRRestartSec    *int
	GRStaleSec      *int
	Multihop        bool
	Relationship    string
	MD5             string
	Import          PolicyHit
	Export          PolicyHit
}

// Resolve applies field inheritance and the policy chain. Policies are the
// relationship rows; only the effective relationship is consulted. ix is
// used only when the session kind is ix.
func Resolve(session models.PeeringSession, group *models.PeeringGroup, ix *models.PeeringIX, policies []models.PeeringRelationshipPolicy) Effective {
	var out Effective
	out.RemoteASN = session.RemoteASN
	out.GTSMHops = session.GTSMHops
	out.BFDEnabled = session.BFDEnabled
	out.BFDMinTxMs = session.BFDMinTxMs
	out.BFDMinRxMs = session.BFDMinRxMs
	out.BFDMultiplier = session.BFDMultiplier
	out.GracefulRestart = session.GracefulRestart
	out.GRRestartSec = session.GRRestartSec
	out.GRStaleSec = session.GRStaleSec
	out.Relationship = session.Relationship
	if group != nil {
		if out.RemoteASN == nil {
			out.RemoteASN = group.RemoteASN
		}
		if out.GTSMHops == nil {
			out.GTSMHops = group.GTSMHops
		}
		if out.BFDEnabled == nil {
			out.BFDEnabled = group.BFDEnabled
		}
		if out.BFDMinTxMs == nil {
			out.BFDMinTxMs = group.BFDMinTxMs
		}
		if out.BFDMinRxMs == nil {
			out.BFDMinRxMs = group.BFDMinRxMs
		}
		if out.BFDMultiplier == nil {
			out.BFDMultiplier = group.BFDMultiplier
		}
		if out.GracefulRestart == nil {
			out.GracefulRestart = group.GracefulRestart
		}
		if out.GRRestartSec == nil {
			out.GRRestartSec = group.GRRestartSec
		}
		if out.GRStaleSec == nil {
			out.GRStaleSec = group.GRStaleSec
		}
		if out.Relationship == "" {
			out.Relationship = group.Relationship
		}
	}
	if session.Multihop != nil {
		out.Multihop = *session.Multihop
	} else if group != nil && group.Multihop != nil {
		out.Multihop = *group.Multihop
	}
	out.MD5 = sessionMD5(session, group)
	out.Import = pickPolicy(session.Kind, session.ImportPolicyKind, session.ImportPolicyID, group, ix, "in", out.Relationship, policies)
	out.Export = pickPolicy(session.Kind, session.ExportPolicyKind, session.ExportPolicyID, group, ix, "out", out.Relationship, policies)
	return out
}

func sessionMD5(session models.PeeringSession, group *models.PeeringGroup) string {
	if session.MD5Clear {
		return ""
	}
	if session.MD5Secret != "" {
		return session.MD5Secret
	}
	if group != nil {
		return group.MD5Secret
	}
	return ""
}

func pickPolicy(sessionKind, kind string, id *uint, group *models.PeeringGroup, ix *models.PeeringIX, direction, relationship string, policies []models.PeeringRelationshipPolicy) PolicyHit {
	if kind != "" && id != nil && *id != 0 {
		return PolicyHit{Kind: kind, ID: *id, Source: "session"}
	}
	if group != nil {
		gKind, gID := group.ImportPolicyKind, group.ImportPolicyID
		if direction == "out" {
			gKind, gID = group.ExportPolicyKind, group.ExportPolicyID
		}
		if gKind != "" && gID != nil && *gID != 0 {
			return PolicyHit{Kind: gKind, ID: *gID, Source: "group"}
		}
	}
	if sessionKind == "ix" && ix != nil {
		xKind, xID := ix.ImportPolicyKind, ix.ImportPolicyID
		if direction == "out" {
			xKind, xID = ix.ExportPolicyKind, ix.ExportPolicyID
		}
		if xKind != "" && xID != nil && *xID != 0 {
			return PolicyHit{Kind: xKind, ID: *xID, Source: "ix"}
		}
	}
	for _, p := range policies {
		if p.Relationship == relationship && p.Direction == direction && p.ObjectKind != "" && p.ObjectID != 0 {
			return PolicyHit{Kind: p.ObjectKind, ID: p.ObjectID, Source: "relationship"}
		}
	}
	return PolicyHit{}
}
