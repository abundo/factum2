package alert

import (
	"fmt"
	"strings"
)

// Fingerprint builds the canonical incident key: rule + resource + perspective.
// check_id is included so multiple checks of the same type on one resource
// stay distinct.
func Fingerprint(checkID uint, checkType, resourceKind string, resourceID uint, perspectiveID string) string {
	if resourceKind == "" {
		resourceKind = "device"
	}
	if perspectiveID == "" {
		perspectiveID = "local"
	}
	checkType = strings.TrimSpace(checkType)
	return fmt.Sprintf("c%d|%s|%s|%d|%s", checkID, checkType, resourceKind, resourceID, perspectiveID)
}
