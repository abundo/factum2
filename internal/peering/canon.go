package peering

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
)

// CanonEntry is one accepted prefix in the hash input.
// A nil GE or LE is the canonical "-".
type CanonEntry struct {
	Prefix string
	GE     *int
	LE     *int
}

// CanonicalHash is SHA-256 of the sorted unique "prefix|ge|le" lines
// joined by newlines. An empty set returns "" so it is not an accepted set.
func CanonicalHash(entries []CanonEntry) string {
	if len(entries) == 0 {
		return ""
	}
	lines := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		line := e.Prefix + "|" + canonLen(e.GE) + "|" + canonLen(e.LE)
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func canonLen(n *int) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(*n)
}
