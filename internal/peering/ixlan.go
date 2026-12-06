package peering

import (
	"net/netip"
)

// PermitAcceptsLanNLRI reports whether a permit would accept the IX LAN
// prefix or a more-specific of it. lo is ge when set, otherwise the permit
// length. hi is le when set, otherwise the permit length.
func PermitAcceptsLanNLRI(prefix netip.Prefix, ge, le *int, lan netip.Prefix) bool {
	if !prefix.Addr().IsValid() || !lan.Addr().IsValid() || prefix.Addr().Is4() != lan.Addr().Is4() {
		return false
	}
	lo, hi := lengthBounds(prefix.Bits(), ge, le)
	if prefix.Bits() <= lan.Bits() && prefix.Contains(lan.Addr()) && lo <= lan.Bits() && lan.Bits() <= hi {
		return true
	}
	if lan.Bits() <= prefix.Bits() && lan.Contains(prefix.Addr()) && lo <= prefix.Bits() && prefix.Bits() <= hi {
		return true
	}
	return false
}

// lengthBounds is the inclusive prefix-length window of one prefix-list entry.
func lengthBounds(bits int, ge, le *int) (lo, hi int) {
	lo, hi = bits, bits
	if ge != nil && *ge > 0 {
		lo = *ge
	}
	if le != nil && *le > 0 {
		hi = *le
	}
	if lo < bits {
		lo = bits
	}
	if hi < lo {
		hi = lo
	}
	return lo, hi
}

// guardCoversLan reports whether the permit entries accept the LAN prefix
// and every longer prefix of it, up to the family maximum.
func guardCoversLan(entries []parsedEntry, lan netip.Prefix) bool {
	if !lan.Addr().IsValid() {
		return false
	}
	maxLen := 32
	if lan.Addr().Is6() {
		maxLen = 128
	}
	regions := []coverRegion{{prefix: lan, lo: lan.Bits(), hi: maxLen}}
	for _, e := range entries {
		p, err := netip.ParsePrefix(e.prefix)
		if err != nil {
			continue
		}
		lo, hi := lengthBounds(p.Bits(), e.ge, e.le)
		if hi > maxLen {
			hi = maxLen
		}
		next := make([]coverRegion, 0, len(regions))
		for _, region := range regions {
			next = append(next, subtractPermit(region, p, lo, hi)...)
			if len(next) > 4096 {
				return false
			}
		}
		regions = next
		if len(regions) == 0 {
			return true
		}
	}
	return len(regions) == 0
}

type coverRegion struct {
	prefix netip.Prefix
	lo, hi int
}

func subtractPermit(region coverRegion, permit netip.Prefix, lo, hi int) []coverRegion {
	if region.lo > region.hi || hi < region.lo || lo > region.hi || !prefixesOverlap(region.prefix, permit) {
		return []coverRegion{region}
	}
	if permit.Bits() <= region.prefix.Bits() && permit.Contains(region.prefix.Addr()) {
		coverLo := region.lo
		if lo > coverLo {
			coverLo = lo
		}
		coverHi := region.hi
		if hi < coverHi {
			coverHi = hi
		}
		if coverLo > coverHi {
			return []coverRegion{region}
		}
		var out []coverRegion
		if region.lo < coverLo {
			out = append(out, coverRegion{prefix: region.prefix, lo: region.lo, hi: coverLo - 1})
		}
		if coverHi < region.hi {
			out = append(out, coverRegion{prefix: region.prefix, lo: coverHi + 1, hi: region.hi})
		}
		return out
	}
	if region.prefix.Bits() >= permit.Bits() || !region.prefix.Contains(permit.Addr()) {
		return []coverRegion{region}
	}
	var out []coverRegion
	if region.lo < permit.Bits() {
		belowHi := region.hi
		if belowHi >= permit.Bits() {
			belowHi = permit.Bits() - 1
		}
		if region.lo <= belowHi {
			out = append(out, coverRegion{prefix: region.prefix, lo: region.lo, hi: belowHi})
		}
	}
	for _, sib := range siblingPrefixes(region.prefix, permit) {
		sibLo := region.lo
		if sib.Bits() > sibLo {
			sibLo = sib.Bits()
		}
		if sibLo <= region.hi {
			out = append(out, coverRegion{prefix: sib, lo: sibLo, hi: region.hi})
		}
	}
	childLo := region.lo
	if permit.Bits() > childLo {
		childLo = permit.Bits()
	}
	if childLo <= region.hi {
		out = append(out, subtractPermit(coverRegion{prefix: permit, lo: childLo, hi: region.hi}, permit, lo, hi)...)
	}
	return out
}

func prefixesOverlap(a, b netip.Prefix) bool {
	if a.Addr().BitLen() != b.Addr().BitLen() {
		return false
	}
	if a.Bits() <= b.Bits() {
		return a.Contains(b.Addr())
	}
	return b.Contains(a.Addr())
}

func siblingPrefixes(parent, child netip.Prefix) []netip.Prefix {
	var out []netip.Prefix
	cur := parent.Masked()
	for cur.Bits() < child.Bits() {
		bit := addrBit(child.Addr(), cur.Bits())
		zero := childPrefix(cur, 0)
		one := childPrefix(cur, 1)
		if bit == 0 {
			out = append(out, one)
			cur = zero
		} else {
			out = append(out, zero)
			cur = one
		}
	}
	return out
}

func childPrefix(parent netip.Prefix, bit int) netip.Prefix {
	raw := append([]byte(nil), parent.Addr().AsSlice()...)
	index := parent.Bits()
	if index/8 < len(raw) {
		mask := byte(1 << (7 - index%8))
		if bit == 0 {
			raw[index/8] &^= mask
		} else {
			raw[index/8] |= mask
		}
	}
	addr, ok := netip.AddrFromSlice(raw)
	if !ok {
		return parent
	}
	return netip.PrefixFrom(addr, parent.Bits()+1).Masked()
}

func addrBit(addr netip.Addr, bit int) int {
	raw := addr.AsSlice()
	if bit < 0 || bit/8 >= len(raw) {
		return 0
	}
	if raw[bit/8]&(1<<(7-bit%8)) != 0 {
		return 1
	}
	return 0
}
