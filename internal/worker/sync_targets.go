package worker

import (
	"slices"

	"github.com/abundo/factum2/models"
)

// HousekeepingTarget is the in-process job that trims persisted job
// history (internal/housekeeping). It is a valid StartJob / scheduler
// target, but not a SyncTargets entry: it is never dispatched to a worker,
// never included in "Sync all", and is not gated by a Settings enable
// switch. Operators schedule it themselves.
const HousekeepingTarget = "housekeeping"

// NetboxDeltaTarget applies NetBox object-changes since the last cursor
// (factum2-netbox sync --delta). It is a job target when NetBox is enabled,
// scheduled and triggered on its own. It is not a SyncTargets entry, so
// "Sync all" keeps running the full netbox inventory sync only.
//
// The worker command is "netbox". Dispatch appends "--delta". A
// worker.commands entry named netbox-delta is not used.
const NetboxDeltaTarget = "netbox-delta"

// PeeringIRRTarget expands IRR prefix-lists on the primary. It is a job
// target, not a sync target: Sync all does not run it, and it is not
// dispatched to a worker.
const PeeringIRRTarget = "peering-irr"

// commandForJobTarget maps a job target onto one worker command and the
// extra argv the hub may append. roles are the names from the node's hello.
// A normal target matches a command of the same name and sends no args.
func commandForJobTarget(target string, roles []string) (command string, args []string, ok bool) {
	if target == NetboxDeltaTarget {
		if slices.Contains(roles, "netbox") {
			return "netbox", []string{"--delta"}, true
		}
		return "", nil, false
	}
	if target == PeeringIRRTarget {
		return "", nil, false
	}
	if slices.Contains(roles, target) {
		return target, nil, true
	}
	return "", nil, false
}

// SyncTargets lists the systems that can be synced from the web UI. Each
// name doubles as the role/command name a factum2-worker instance activates
// to handle it - each one matches a corresponding "factum2-<name> sync" CLI
// command.
var SyncTargets = []string{"becs", "netbox", "lime", "librenms", "icinga", "oxidized", "prometheus", "dns", "certs", "device-sync"}

// sourceSyncTargets are the systems that feed Factum, as opposed to the
// downstream destinations synced from Factum. See docs/architecture.md "Sync model"
// section. Mirrors SyncOverviewPage.vue's targetInfo section:'source'
// entries. device-sync reads live devices and writes NetBox, which then
// triggers factum2-netbox; it is a source, not a destination.
var sourceSyncTargets = map[string]bool{
	"becs":           true,
	"netbox":         true,
	"lime":           true,
	"device-sync":    true,
	PeeringIRRTarget: true,
}

func IsValidSyncTarget(target string) bool {
	return slices.Contains(SyncTargets, target)
}

// IsValidJobTarget is the set StartJob / ApiSyncTrigger / the scheduler
// will accept: every sync target, plus housekeeping.
func IsValidJobTarget(target string) bool {
	return target == HousekeepingTarget || target == NetboxDeltaTarget || target == PeeringIRRTarget || IsValidSyncTarget(target)
}

// SequencedSyncAllTargets orders targets (expected to already be filtered
// to enabled ones via EnabledSyncTargets) sources-first, destinations-
// second, preserving each group's relative order - the dispatch order
// StartJob's sequential batch path uses for "Sync all", so a destination
// sync never races a source sync that's still refreshing the data it
// reads.
func SequencedSyncAllTargets(targets []string) []string {
	ordered := make([]string, 0, len(targets))
	for _, t := range targets {
		if sourceSyncTargets[t] {
			ordered = append(ordered, t)
		}
	}
	for _, t := range targets {
		if !sourceSyncTargets[t] {
			ordered = append(ordered, t)
		}
	}
	return ordered
}

// EnabledSyncTargets filters SyncTargets down to the ones activated in
// Settings (the same *_enabled switches the admin Settings page edits). A
// nil pointer (the zero value until an admin explicitly flips the switch)
// means "not enabled".
func EnabledSyncTargets(s *models.Settings) []string {
	enabled := map[string]*bool{
		"becs":        s.BecsEnabled,
		"netbox":      s.NetboxEnabled,
		"lime":        s.LimeEnabled,
		"librenms":    s.LibrenmsEnabled,
		"icinga":      s.IcingaEnabled,
		"oxidized":    s.OxidizedEnabled,
		"prometheus":  s.PrometheusEnabled,
		"dns":         s.DnsEnabled,
		"certs":       s.CertsEnabled,
		"device-sync": s.DeviceSyncEnabled,
	}
	out := make([]string, 0, len(SyncTargets))
	for _, t := range SyncTargets {
		if enabled[t] != nil && *enabled[t] {
			out = append(out, t)
		}
	}
	return out
}
