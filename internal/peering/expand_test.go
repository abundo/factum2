package peering

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestExpandMembersRoutesAndSkips(t *testing.T) {
	le := 24
	query := func(ctx context.Context, kind, name string) ([]Object, error) {
		switch name {
		case "AS-EXAMPLE":
			return []Object{{Class: "as-set", Key: "AS-EXAMPLE", Members: []string{"AS65000", "AS-OTHER", "REMARKS"}}}, nil
		case "AS-OTHER":
			return []Object{{Class: "as-set", Key: "AS-OTHER", Members: []string{"AS65001"}}}, nil
		case "origin:AS65000":
			return []Object{
				{Class: "route", Prefix: "192.0.2.0/24", Origin: "AS65000"},
				{Class: "route", Prefix: "192.0.2.0/25", Origin: "AS65000"},
				{Class: "route", Prefix: "0.0.0.0/0", Origin: "AS65000"},
				{Class: "route6", Prefix: "2001:db8::/32", Origin: "AS65000"},
				{Class: "route", Prefix: "not-a-prefix", Origin: "AS65000"},
				{Class: "route", Prefix: "198.51.100.0/24", Origin: "AS65001"},
			}, nil
		case "origin:AS65001":
			return []Object{{Class: "route", Prefix: "198.51.100.0/24", Origin: "AS65001"}}, nil
		default:
			return nil, nil
		}
	}
	got, warnings, err := Expand(context.Background(), query, []string{"ripe"}, "AS-EXAMPLE", "ipv4", 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Prefix != "192.0.2.0/24" || got[1].Prefix != "198.51.100.0/24" {
		t.Fatalf("prefixes = %+v", got)
	}
	if got[0].GE != nil || got[0].LE == nil || *got[0].LE != le {
		t.Fatalf("bounds = %+v", got[0])
	}
	text := strings.Join(warnings, "\n")
	if !strings.Contains(text, "skipped") || !strings.Contains(text, "REMARKS") {
		t.Fatalf("warnings = %q", text)
	}
}

func TestExpandMissingRoot(t *testing.T) {
	query := func(context.Context, string, string) ([]Object, error) { return nil, nil }
	_, _, err := Expand(context.Background(), query, []string{"ripe", "radb"}, "AS-MISSING", "ipv4", 24)
	if err == nil || !strings.Contains(err.Error(), "as-set not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestExpandRipeFailRadbSuccess(t *testing.T) {
	query := func(ctx context.Context, kind, name string) ([]Object, error) {
		if kind == "ripe" {
			return nil, errors.New("down")
		}
		if name == "AS-EXAMPLE" {
			return []Object{{Class: "as-set", Key: "AS-EXAMPLE", Members: []string{"AS65000"}}}, nil
		}
		return []Object{{Class: "route", Prefix: "192.0.2.0/24", Origin: "AS65000"}}, nil
	}
	got, warnings, err := Expand(context.Background(), query, []string{"ripe", "radb"}, "AS-EXAMPLE", "ipv4", 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(strings.Join(warnings, " "), "ripe") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestExpandCycleAndDepth(t *testing.T) {
	query := func(ctx context.Context, kind, name string) ([]Object, error) {
		switch name {
		case "AS-A":
			return []Object{{Class: "as-set", Key: "AS-A", Members: []string{"AS-B"}}}, nil
		case "AS-B":
			return []Object{{Class: "as-set", Key: "AS-B", Members: []string{"AS-A"}}}, nil
		default:
			return nil, nil
		}
	}
	got, _, err := Expand(context.Background(), query, []string{"ripe"}, "AS-A", "ipv4", 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("cycle produced %+v", got)
	}

	query = func(ctx context.Context, kind, name string) ([]Object, error) {
		return []Object{{Class: "as-set", Key: name, Members: []string{name + "X"}}}, nil
	}
	_, warnings, err := Expand(context.Background(), query, []string{"ripe"}, "AS-0", "ipv4", 24)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(warnings, " "), "depth cap") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestExpandCap(t *testing.T) {
	prev := candidateLimit
	candidateLimit = 1
	t.Cleanup(func() { candidateLimit = prev })
	query := func(ctx context.Context, kind, name string) ([]Object, error) {
		if name == "AS-EXAMPLE" {
			return []Object{{Class: "as-set", Key: "AS-EXAMPLE", Members: []string{"AS65000"}}}, nil
		}
		return []Object{
			{Class: "route", Prefix: "192.0.2.0/24", Origin: "AS65000"},
			{Class: "route", Prefix: "198.51.100.0/24", Origin: "AS65000"},
		}, nil
	}
	_, _, err := Expand(context.Background(), query, []string{"ripe"}, "AS-EXAMPLE", "ipv4", 24)
	if err == nil || !strings.Contains(err.Error(), "larger than 1") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseWhoisAndRIPE(t *testing.T) {
	text := "% RIPE\n\nas-set: AS-EXAMPLE\nmembers: AS65000, AS-OTHER\nmnt-by: EXAMPLE-MNT\n\nroute: 192.0.2.0/24\norigin: AS65000\nremarks: ignore\n"
	objs := parseWhois(text)
	if len(objs) != 2 || objs[0].Key != "AS-EXAMPLE" || len(objs[0].Members) != 2 || objs[1].Prefix != "192.0.2.0/24" {
		t.Fatalf("whois = %+v", objs)
	}
	raw := []byte(`{"objects":{"object":[{"type":"as-set","attributes":{"attribute":[{"name":"as-set","value":"AS-EXAMPLE"},{"name":"members","value":"AS65000"}]}}]}}`)
	ripe, err := parseRIPE(raw)
	if err != nil || len(ripe) != 1 || ripe[0].Members[0] != "AS65000" {
		t.Fatalf("ripe = %+v err=%v", ripe, err)
	}
}
