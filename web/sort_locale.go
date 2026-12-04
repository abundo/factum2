package web

import (
	"fmt"
	"strings"
)

// normalizeSortLocale accepts a blank tag (browser language) or one of the
// languages the profile page offers. The stored value is the lowercase tag.
func normalizeSortLocale(raw string) (string, error) {
	tag := strings.ToLower(strings.TrimSpace(raw))
	switch tag {
	case "", "sv", "en", "nb", "nn", "da", "fi", "is":
		return tag, nil
	default:
		return "", fmt.Errorf("sort language must be empty or one of sv, en, nb, nn, da, fi, is")
	}
}
