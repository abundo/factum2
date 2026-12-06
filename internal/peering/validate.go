package peering

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const (
	seqMin = 1
	seqMax = 999999
)

var (
	nameToken = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,62}$`)
	asSetName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_:-]{0,127}$`)
)

// ValidName reports whether s is a prefix-list, route-map, or similar token.
func ValidName(s string) bool {
	return nameToken.MatchString(s)
}

func validFamily(family string) bool {
	return family == "ipv4" || family == "ipv6"
}

func familyMaxLen(family string) int {
	if family == "ipv6" {
		return 128
	}
	return 32
}

func defaultMaxLen(family string) int {
	if family == "ipv6" {
		return 48
	}
	return 24
}

// ParseFilterPrefix parses a masked prefix of the given family.
// Host bits and a missing length are rejected.
func ParseFilterPrefix(raw, family string) (netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		if strings.Contains(err.Error(), "bits set") {
			return netip.Prefix{}, statusErr(400, "prefix has host bits set")
		}
		return netip.Prefix{}, statusErr(400, "prefix is not a masked prefix")
	}
	if p.Addr() != p.Masked().Addr() {
		return netip.Prefix{}, statusErr(400, "prefix has host bits set")
	}
	want6 := family == "ipv6"
	if p.Addr().Is6() != want6 {
		return netip.Prefix{}, statusErrf(400, "prefix %s is the wrong family", p.String())
	}
	return p, nil
}

// RejectIfTooSpecific reports a prefix longer than maxLen.
func RejectIfTooSpecific(p netip.Prefix, maxLen int) error {
	if maxLen <= 0 {
		return nil
	}
	if p.Bits() > maxLen {
		return statusErrf(400, "prefix %s is longer than max_len %d", p.String(), maxLen)
	}
	return nil
}

func validLengthBound(p netip.Prefix, ge, le *int, maxLen int) error {
	floor := p.Bits()
	ceil := familyMaxLen(v4v6(p))
	if maxLen > 0 && maxLen < ceil {
		ceil = maxLen
	}
	check := func(label string, n int) error {
		if n < floor || n > ceil {
			return statusErrf(400, "%s %d is outside %d..%d", label, n, floor, ceil)
		}
		return nil
	}
	if ge != nil {
		if err := check("ge", *ge); err != nil {
			return err
		}
	}
	if le != nil {
		if err := check("le", *le); err != nil {
			return err
		}
	}
	if ge != nil && le != nil && *ge > *le {
		return statusErr(400, "ge is greater than le")
	}
	return nil
}

func v4v6(p netip.Prefix) string {
	if p.Addr().Is6() {
		return "ipv6"
	}
	return "ipv4"
}

func validSeq(seq int) error {
	if seq < seqMin || seq > seqMax {
		return statusErr(400, "seq must be 1..999999")
	}
	return nil
}

func validCommunity(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	left, right, ok := strings.Cut(s, ":")
	if !ok || strings.Contains(right, ":") {
		return statusErr(400, "community must be ASN:value")
	}
	if !communityPart(left) || !communityPart(right) {
		return statusErr(400, "community must be ASN:value")
	}
	return nil
}

func communityPart(s string) bool {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || s != strconv.FormatUint(n, 10) {
		return false
	}
	return true
}

func validRelationship(s string) bool {
	switch s {
	case "customer", "peer", "transit":
		return true
	}
	return false
}

func validDirection(s string) bool {
	return s == "in" || s == "out"
}

func validOrigin(s string) bool {
	switch s {
	case "manual", "irr", "rpki_manual":
		return true
	}
	return false
}
