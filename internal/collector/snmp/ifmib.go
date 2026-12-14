// Package snmp implements IF-MIB discovery and counter polling for native metrics.
package snmp

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// IF-MIB / IF-MIB high capacity OIDs.
const (
	OIDIfDescr       = "1.3.6.1.2.1.2.2.1.2"
	OIDIfOperStatus  = "1.3.6.1.2.1.2.2.1.8"
	OIDIfInErrors    = "1.3.6.1.2.1.2.2.1.14"
	OIDIfName        = "1.3.6.1.2.1.31.1.1.1.1"
	OIDIfHCInOctets  = "1.3.6.1.2.1.31.1.1.1.6"
	OIDIfHCOutOctets = "1.3.6.1.2.1.31.1.1.1.10"
	OIDIfHighSpeed   = "1.3.6.1.2.1.31.1.1.1.15"

	defaultMaxOids = 45
)

// InterfaceCounters is one IF-MIB row keyed by ifIndex.
type InterfaceCounters struct {
	IfIndex    int
	IfName     string
	IfDescr    string
	OperUp     bool
	InOctets   uint64
	OutOctets  uint64
	InErrors   uint64
	SpeedMbps  uint64
	HasIn      bool
	HasOut     bool
	HasErrors  bool
	HasSpeed   bool
	HasOper    bool
}

// Value is one SNMP GET/WALK cell.
type Value struct {
	Text   string
	U      uint64
	OK     bool
	IsText bool
}

// Querier is the SNMP surface used by discovery/poll (mockable in tests).
type Querier interface {
	Walk(base string) (map[int]Value, error)
	Get(oids []string) (map[string]Value, error)
	Close() error
}

// Open connects a SNMPv2c client. address may be IPv4 or IPv6 (bracketed or not).
func Open(ctx context.Context, address, community string, timeout time.Duration) (Querier, error) {
	host, port, err := splitHostPort(address)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	g := &gosnmp.GoSNMP{
		Target:         host,
		Port:           port,
		Community:      community,
		Version:        gosnmp.Version2c,
		Timeout:        timeout,
		Retries:        1,
		MaxRepetitions: 50,
		MaxOids:        defaultMaxOids,
		Context:        ctx,
	}
	if err := g.Connect(); err != nil {
		return nil, fmt.Errorf("snmp: connect %s: %w", address, err)
	}
	return &gosnmpClient{g: g}, nil
}

func splitHostPort(address string) (string, uint16, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", 0, fmt.Errorf("snmp: empty address")
	}
	host := address
	port := uint16(161)
	if h, p, err := net.SplitHostPort(address); err == nil {
		host = h
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return "", 0, fmt.Errorf("snmp: bad port in %q: %w", address, err)
		}
		port = uint16(n)
	} else if strings.Count(address, ":") > 1 && !strings.HasPrefix(address, "[") {
		// Bare IPv6 without port.
		host = address
	}
	return host, port, nil
}

type gosnmpClient struct {
	g *gosnmp.GoSNMP
}

func (c *gosnmpClient) Close() error {
	if c != nil && c.g != nil && c.g.Conn != nil {
		return c.g.Conn.Close()
	}
	return nil
}

func (c *gosnmpClient) Walk(base string) (map[int]Value, error) {
	out := map[int]Value{}
	err := c.g.BulkWalk(base, func(pdu gosnmp.SnmpPDU) error {
		if pdu.Type == gosnmp.NoSuchObject || pdu.Type == gosnmp.NoSuchInstance || pdu.Type == gosnmp.EndOfMibView {
			return nil
		}
		idx, ok := indexOf(pdu.Name, base)
		if !ok {
			return nil
		}
		out[idx] = valueFromPDU(pdu)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snmp: walk %s: %w", base, err)
	}
	return out, nil
}

func (c *gosnmpClient) Get(oids []string) (map[string]Value, error) {
	pkt, err := c.g.Get(oids)
	if err != nil {
		return nil, fmt.Errorf("snmp: get: %w", err)
	}
	if pkt.Error != gosnmp.NoError {
		return nil, fmt.Errorf("snmp: get error %d", pkt.Error)
	}
	out := make(map[string]Value, len(pkt.Variables))
	for _, pdu := range pkt.Variables {
		if pdu.Type == gosnmp.NoSuchObject || pdu.Type == gosnmp.NoSuchInstance || pdu.Type == gosnmp.EndOfMibView {
			continue
		}
		out[normalizeOID(pdu.Name)] = valueFromPDU(pdu)
	}
	return out, nil
}

// DiscoverNames walks ifName (preferred) and ifDescr for ifIndex → name maps.
func DiscoverNames(q Querier) (names map[int]string, descr map[int]string, err error) {
	namesCol, err := q.Walk(OIDIfName)
	if err != nil {
		return nil, nil, err
	}
	descrCol, err := q.Walk(OIDIfDescr)
	if err != nil {
		return nil, nil, err
	}
	names = columnText(namesCol)
	descr = columnText(descrCol)
	return names, descr, nil
}

// PollIndexes GETs counters for the given ifIndexes.
func PollIndexes(q Querier, indexes []int) ([]InterfaceCounters, error) {
	if len(indexes) == 0 {
		return nil, nil
	}
	var oids []string
	for _, idx := range indexes {
		s := strconv.Itoa(idx)
		oids = append(oids,
			OIDIfHCInOctets+"."+s,
			OIDIfHCOutOctets+"."+s,
			OIDIfHighSpeed+"."+s,
			OIDIfOperStatus+"."+s,
			OIDIfInErrors+"."+s,
		)
	}
	outByIdx := map[int]*InterfaceCounters{}
	for _, idx := range indexes {
		outByIdx[idx] = &InterfaceCounters{IfIndex: idx}
	}
	for start := 0; start < len(oids); start += defaultMaxOids {
		end := start + defaultMaxOids
		if end > len(oids) {
			end = len(oids)
		}
		got, err := q.Get(oids[start:end])
		if err != nil {
			return nil, err
		}
		for oid, v := range got {
			idx, col, ok := parseColumnOID(oid)
			if !ok {
				continue
			}
			row := outByIdx[idx]
			if row == nil {
				continue
			}
			switch col {
			case OIDIfHCInOctets:
				if v.OK {
					row.InOctets = v.U
					row.HasIn = true
				}
			case OIDIfHCOutOctets:
				if v.OK {
					row.OutOctets = v.U
					row.HasOut = true
				}
			case OIDIfHighSpeed:
				if v.OK {
					row.SpeedMbps = v.U
					row.HasSpeed = true
				}
			case OIDIfOperStatus:
				if v.OK {
					row.OperUp = v.U == 1
					row.HasOper = true
				}
			case OIDIfInErrors:
				if v.OK {
					row.InErrors = v.U
					row.HasErrors = true
				}
			}
		}
	}
	out := make([]InterfaceCounters, 0, len(indexes))
	for _, idx := range indexes {
		out = append(out, *outByIdx[idx])
	}
	return out, nil
}

// MatchByName maps inventory interface names to SNMP ifIndex.
// Prefers ifName; falls back to ifDescr. Case-insensitive when exact fails.
// Ambiguous matches are skipped (no silent merge).
func MatchByName(ifNames, ifDescrs map[int]string, wantNames []string) map[string]int {
	want := make(map[string]struct{}, len(wantNames))
	for _, n := range wantNames {
		n = strings.TrimSpace(n)
		if n != "" {
			want[n] = struct{}{}
		}
	}
	exactName := indexByUniqueName(ifNames)
	exactDescr := indexByUniqueName(ifDescrs)
	foldName := indexByUniqueFold(ifNames)
	foldDescr := indexByUniqueFold(ifDescrs)

	out := map[string]int{}
	used := map[int]bool{}
	for name := range want {
		if idx, ok := exactName[name]; ok && !used[idx] {
			out[name] = idx
			used[idx] = true
			continue
		}
		if idx, ok := exactDescr[name]; ok && !used[idx] {
			out[name] = idx
			used[idx] = true
			continue
		}
		key := strings.ToLower(name)
		if idx, ok := foldName[key]; ok && !used[idx] {
			out[name] = idx
			used[idx] = true
			continue
		}
		if idx, ok := foldDescr[key]; ok && !used[idx] {
			out[name] = idx
			used[idx] = true
		}
	}
	return out
}

func indexByUniqueName(names map[int]string) map[string]int {
	counts := map[string]int{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		counts[n]++
	}
	out := map[string]int{}
	for idx, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || counts[n] != 1 {
			continue
		}
		out[n] = idx
	}
	return out
}

func indexByUniqueFold(names map[int]string) map[string]int {
	counts := map[string]int{}
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		counts[n]++
	}
	out := map[string]int{}
	for idx, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" || counts[n] != 1 {
			continue
		}
		out[n] = idx
	}
	return out
}

// DeltaCounter returns the increase from prev to next. A wrap/reset
// (next < prev) yields (next, true) so callers can avoid negative rates.
func DeltaCounter(prev, next uint64) (delta uint64, reset bool) {
	if next < prev {
		return next, true
	}
	return next - prev, false
}

func normalizeOID(oid string) string {
	return strings.TrimPrefix(oid, ".")
}

func indexOf(oid, base string) (int, bool) {
	oid = normalizeOID(oid)
	base = normalizeOID(base)
	prefix := base + "."
	if !strings.HasPrefix(oid, prefix) {
		return 0, false
	}
	rest := oid[len(prefix):]
	if rest == "" || strings.Contains(rest, ".") {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func parseColumnOID(oid string) (idx int, column string, ok bool) {
	oid = normalizeOID(oid)
	for _, base := range []string{
		OIDIfHCInOctets, OIDIfHCOutOctets, OIDIfHighSpeed, OIDIfOperStatus, OIDIfInErrors,
	} {
		if idx, ok := indexOf(oid, base); ok {
			return idx, base, true
		}
	}
	return 0, "", false
}

func valueFromPDU(pdu gosnmp.SnmpPDU) Value {
	switch pdu.Type {
	case gosnmp.OctetString:
		switch v := pdu.Value.(type) {
		case []byte:
			return Value{Text: strings.Trim(string(v), " \x00"), IsText: true, OK: true}
		case string:
			return Value{Text: strings.Trim(v, " \x00"), IsText: true, OK: true}
		default:
			return Value{Text: fmt.Sprint(pdu.Value), IsText: true, OK: true}
		}
	default:
		if u, ok := pduUint(pdu.Value); ok {
			return Value{U: u, OK: true}
		}
		return Value{}
	}
}

func pduUint(v any) (uint64, bool) {
	switch n := v.(type) {
	case uint64:
		return n, true
	case uint32:
		return uint64(n), true
	case uint:
		return uint64(n), true
	case int:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int32:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	default:
		return 0, false
	}
}

func columnText(cols map[int]Value) map[int]string {
	out := make(map[int]string, len(cols))
	for idx, v := range cols {
		if v.IsText {
			out[idx] = v.Text
		}
	}
	return out
}
