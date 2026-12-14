package snmp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDeltaCounterReset(t *testing.T) {
	d, reset := DeltaCounter(100, 150)
	if reset || d != 50 {
		t.Fatalf("got delta=%d reset=%v", d, reset)
	}
	d, reset = DeltaCounter(1000, 10)
	if !reset || d != 10 {
		t.Fatalf("reset: delta=%d reset=%v", d, reset)
	}
	d, reset = DeltaCounter(0, 0)
	if reset || d != 0 {
		t.Fatalf("zero: delta=%d reset=%v", d, reset)
	}
}

func TestMatchByNameSurvivesIfIndexChange(t *testing.T) {
	before := MatchByName(
		map[int]string{10: "Ethernet1", 11: "Ethernet2"},
		map[int]string{10: "eth1", 11: "eth2"},
		[]string{"Ethernet1", "Ethernet2"},
	)
	if before["Ethernet1"] != 10 || before["Ethernet2"] != 11 {
		t.Fatalf("before %+v", before)
	}
	after := MatchByName(
		map[int]string{20: "Ethernet1", 21: "Ethernet2"},
		nil,
		[]string{"Ethernet1", "Ethernet2"},
	)
	if after["Ethernet1"] != 20 || after["Ethernet2"] != 21 {
		t.Fatalf("after %+v", after)
	}
}

func TestMatchByNameSkipsAmbiguous(t *testing.T) {
	got := MatchByName(
		map[int]string{1: "dup", 2: "dup", 3: "ok"},
		nil,
		[]string{"dup", "ok"},
	)
	if _, ok := got["dup"]; ok {
		t.Fatalf("ambiguous should be skipped: %+v", got)
	}
	if got["ok"] != 3 {
		t.Fatalf("ok %+v", got)
	}
}

type fakeQuerier struct {
	walk map[string]map[int]Value
	get  map[string]Value
	err  error
}

func (f *fakeQuerier) Walk(base string) (map[int]Value, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.walk[normalizeOID(base)], nil
}

func (f *fakeQuerier) Get(oids []string) (map[string]Value, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]Value{}
	for _, oid := range oids {
		if v, ok := f.get[normalizeOID(oid)]; ok {
			out[normalizeOID(oid)] = v
		}
	}
	return out, nil
}

func (f *fakeQuerier) Close() error { return nil }

func TestPollIndexes(t *testing.T) {
	q := &fakeQuerier{
		get: map[string]Value{
			OIDIfHCInOctets + ".5":  {U: 100, OK: true},
			OIDIfHCOutOctets + ".5": {U: 200, OK: true},
			OIDIfHighSpeed + ".5":   {U: 1000, OK: true},
			OIDIfOperStatus + ".5":  {U: 1, OK: true},
			OIDIfInErrors + ".5":    {U: 3, OK: true},
		},
	}
	rows, err := PollIndexes(q, []int{5})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].HasIn || rows[0].InOctets != 100 || !rows[0].OperUp {
		t.Fatalf("%+v", rows)
	}
}

func TestDiscoverTimeoutError(t *testing.T) {
	q := &fakeQuerier{err: context.DeadlineExceeded}
	_, _, err := DiscoverNames(q)
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("err %v", err)
	}
}

func TestSplitHostPortIPv6(t *testing.T) {
	host, port, err := splitHostPort("2001:db8::1")
	if err != nil || host != "2001:db8::1" || port != 161 {
		t.Fatalf("%s %d %v", host, port, err)
	}
	host, port, err = splitHostPort("[2001:db8::1]:1161")
	if err != nil || host != "2001:db8::1" || port != 1161 {
		t.Fatalf("%s %d %v", host, port, err)
	}
}
