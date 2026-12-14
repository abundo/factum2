package alert

import (
	"strings"

	"github.com/abundo/factum2/models"
)

// ParseCutoverList splits comma/newline cutover site / hostgroup names.
func ParseCutoverList(raw string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		for _, part := range strings.Split(line, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			key := strings.ToLower(p)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

func listContainsFold(list []string, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, x := range list {
		if strings.EqualFold(x, name) {
			return true
		}
	}
	return false
}

// CutoverAssignsNative reports whether dual-run policy assigns this site
// (or hostgroup) to the native notification owner — ignoring the delivery flag.
func CutoverAssignsNative(settings *models.Settings, site string, hostgroups []string) bool {
	if settings == nil {
		return false
	}
	cutover := ParseCutoverList(settings.NotificationCutoverSites)
	if len(cutover) > 0 {
		if listContainsFold(cutover, site) {
			return true
		}
		for _, hg := range hostgroups {
			if listContainsFold(cutover, hg) {
				return true
			}
		}
		return false
	}
	owner := strings.ToLower(strings.TrimSpace(settings.NotificationOwner))
	if owner == "" {
		owner = models.NotificationOwnerIcinga
	}
	return owner == models.NotificationOwnerNative
}

// NativeOwnsNotifications reports whether the native outbox may notify for a
// resource at the given Factum site (and optional Icinga hostgroup labels).
//
// Dual-run rule (ADR-06 / §17): exactly one owner per fingerprint.
// - If native notifications flag is off → never deliver.
// - Else follow cutover / notification_owner (see CutoverAssignsNative).
func NativeOwnsNotifications(settings *models.Settings, site string, hostgroups []string) bool {
	if settings == nil || settings.NativeNotificationsEnabled == nil || !*settings.NativeNotificationsEnabled {
		return false
	}
	return CutoverAssignsNative(settings, site, hostgroups)
}

// ResolveNotificationOwner returns the recorded owner label for an incident
// (policy intent; independent of whether delivery is currently enabled).
func ResolveNotificationOwner(settings *models.Settings, site string, hostgroups []string) string {
	if settings != nil {
		o := strings.ToLower(strings.TrimSpace(settings.NotificationOwner))
		if o == models.NotificationOwnerNone && len(ParseCutoverList(settings.NotificationCutoverSites)) == 0 {
			return models.NotificationOwnerNone
		}
	}
	if CutoverAssignsNative(settings, site, hostgroups) {
		return models.NotificationOwnerNative
	}
	return models.NotificationOwnerIcinga
}
