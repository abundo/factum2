package peering

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	maxExpandDepth       = 16
	MaxCandidatePrefixes = 200000
	sourceTimeout        = 60 * time.Second
	listTimeout          = 3 * time.Minute
	runTimeout           = 15 * time.Minute
)

// candidateLimit is the prefix cap Expand enforces. Tests lower it.
// Production stays at MaxCandidatePrefixes.
var candidateLimit = MaxCandidatePrefixes

// Object is one RPSL object returned by a source.
type Object struct {
	Class   string
	Key     string
	Members []string
	Origin  string
	Prefix  string
}

// QueryFunc looks up one name or one "origin:AS<n>" on one source kind.
type QueryFunc func(ctx context.Context, kind, query string) ([]Object, error)

var (
	asnToken = regexp.MustCompile(`^(?i:AS)?(\d+)$`)
	setToken = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_:-]{0,127}$`)
)

// Expand walks as-set and route-set members and collects route prefixes
// of one family. sources is the enabled kinds in position order.
// A missing root AS-SET is an error. A found set with no routes is an
// empty candidate, which the caller still records as pending when the
// hash differs.
func Expand(ctx context.Context, query QueryFunc, sources []string, asSet, family string, maxLen int) ([]CanonEntry, []string, error) {
	if query == nil {
		query = liveQuery
	}
	var warnings []string
	asns := map[string]bool{}
	seen := map[string]bool{}

	var walk func(name, class string, depth int) error
	walk = func(name, class string, depth int) error {
		name = strings.ToUpper(strings.TrimSpace(name))
		if name == "" {
			return nil
		}
		if depth > maxExpandDepth {
			warnings = append(warnings, "depth cap at "+name)
			return nil
		}
		key := class + ":" + name
		if seen[key] {
			return nil
		}
		seen[key] = true
		if n, ok := asnNumber(name); ok && class != "route-set" {
			asns[n] = true
			return nil
		}
		if !setToken.MatchString(name) {
			warnings = append(warnings, "skipped member "+name)
			return nil
		}
		obj, warn, err := firstSet(ctx, query, sources, name)
		warnings = append(warnings, warn...)
		if err != nil {
			return err
		}
		if obj == nil {
			warnings = append(warnings, name+" not found")
			return nil
		}
		if n, ok := asnNumber(obj.Key); ok {
			asns[n] = true
		}
		for _, member := range obj.Members {
			if err := walk(member, memberClass(member, obj.Class), depth+1); err != nil {
				return err
			}
		}
		return nil
	}

	root := strings.ToUpper(strings.TrimSpace(asSet))
	if n, ok := asnNumber(root); ok {
		asns[n] = true
	} else if !setToken.MatchString(root) {
		return nil, warnings, fmt.Errorf("as-set not found")
	} else {
		obj, warn, err := firstSet(ctx, query, sources, root)
		warnings = append(warnings, warn...)
		if err != nil {
			return nil, warnings, err
		}
		if obj == nil {
			return nil, warnings, fmt.Errorf("as-set not found")
		}
		seen[obj.Class+":"+strings.ToUpper(root)] = true
		if n, ok := asnNumber(obj.Key); ok {
			asns[n] = true
		}
		for _, member := range obj.Members {
			if err := walk(member, memberClass(member, obj.Class), 1); err != nil {
				return nil, warnings, err
			}
		}
	}

	limit := candidateLimit
	if limit <= 0 {
		limit = MaxCandidatePrefixes
	}
	got := map[string]CanonEntry{}
	for asn := range asns {
		objs, warn, err := allObjects(ctx, query, sources, "origin:AS"+asn)
		warnings = append(warnings, warn...)
		if err != nil {
			return nil, warnings, err
		}
		for _, obj := range objs {
			if obj.Prefix == "" || !originMatches(obj.Origin, asn) {
				continue
			}
			if obj.Class == "route" && family == "ipv6" || obj.Class == "route6" && family == "ipv4" {
				continue
			}
			p, err := ParseFilterPrefix(obj.Prefix, family)
			if err != nil {
				warnings = append(warnings, "skipped "+obj.Prefix)
				continue
			}
			if p.Bits() == 0 || (maxLen > 0 && p.Bits() > maxLen) {
				warnings = append(warnings, "skipped "+p.String())
				continue
			}
			le := maxLen
			entry := CanonEntry{Prefix: p.String(), LE: &le}
			got[entry.Prefix+"|"+canonLen(entry.GE)+"|"+canonLen(entry.LE)] = entry
			if len(got) > limit {
				return nil, warnings, fmt.Errorf("candidate set larger than %d prefixes", limit)
			}
		}
	}
	out := make([]CanonEntry, 0, len(got))
	for _, entry := range got {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Prefix < out[j].Prefix })
	return out, warnings, nil
}

func asnNumber(name string) (string, bool) {
	m := asnToken.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return "", false
	}
	return m[1], true
}

func originMatches(origin, asn string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	n, ok := asnNumber(origin)
	return ok && n == asn
}

func memberClass(member, parent string) string {
	member = strings.TrimSpace(member)
	if _, ok := asnNumber(member); ok {
		return "aut-num"
	}
	upper := strings.ToUpper(member)
	if strings.HasPrefix(upper, "RS-") || (parent == "route-set" && !strings.HasPrefix(upper, "AS")) {
		return "route-set"
	}
	return "as-set"
}

func pickSet(objs []Object, name string) *Object {
	name = strings.ToUpper(name)
	for i := range objs {
		obj := objs[i]
		if obj.Class != "as-set" && obj.Class != "route-set" && obj.Class != "aut-num" {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(obj.Key))
		if key == "" || key == name {
			return &obj
		}
	}
	return nil
}

// firstSet returns the first source that has the named set. An earlier
// source error is a warning when a later source answers. Every source
// failing is an error. Every source missing the object is a nil object.
func firstSet(ctx context.Context, query QueryFunc, sources []string, name string) (*Object, []string, error) {
	var warnings []string
	var lastErr error
	sawSuccess := false
	for _, kind := range sources {
		sctx, cancel := context.WithTimeout(ctx, sourceTimeout)
		objs, err := query(sctx, kind, name)
		cancel()
		if err != nil {
			lastErr = err
			warnings = append(warnings, kind+" "+name+": "+err.Error())
			continue
		}
		sawSuccess = true
		if obj := pickSet(objs, name); obj != nil {
			return obj, warnings, nil
		}
	}
	if !sawSuccess && lastErr != nil {
		return nil, warnings, lastErr
	}
	return nil, warnings, nil
}

// allObjects tries each source. A later success keeps the set and warns
// about earlier failures. Every source failing is an error. Every source
// missing the object is an empty set, not an error.
func allObjects(ctx context.Context, query QueryFunc, sources []string, name string) ([]Object, []string, error) {
	var warnings []string
	var lastErr error
	sawSuccess := false
	for _, kind := range sources {
		sctx, cancel := context.WithTimeout(ctx, sourceTimeout)
		objs, err := query(sctx, kind, name)
		cancel()
		if err != nil {
			lastErr = err
			warnings = append(warnings, kind+" "+name+": "+err.Error())
			continue
		}
		sawSuccess = true
		if len(objs) == 0 {
			continue
		}
		return objs, warnings, nil
	}
	if !sawSuccess && lastErr != nil {
		return nil, warnings, lastErr
	}
	return nil, warnings, nil
}

func liveQuery(ctx context.Context, kind, query string) ([]Object, error) {
	host, err := hostForKind(kind)
	if err != nil {
		return nil, err
	}
	if kind == "ripe" {
		return ripeSearch(ctx, host, query)
	}
	return whoisSearch(ctx, host, query)
}

func ripeSearch(ctx context.Context, host, query string) ([]Object, error) {
	q := query
	inverse := ""
	if name, ok := strings.CutPrefix(query, "origin:"); ok {
		q = name
		inverse = "&inverse-attribute=origin&type-filter=route&type-filter=route6"
	}
	u := "https://" + host + "/search.json?flags=no-filtering&query-string=" + url.QueryEscape(q) + inverse
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := safeHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ripe status %d", res.StatusCode)
	}
	return parseRIPE(body)
}

func whoisSearch(ctx context.Context, host, query string) ([]Object, error) {
	line := query
	if name, ok := strings.CutPrefix(query, "origin:"); ok {
		line = "-i origin " + name
	}
	conn, err := dialPublic(ctx, "tcp", net.JoinHostPort(host, "43"), nil, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(sourceTimeout)
	}
	_ = conn.SetDeadline(deadline)
	if _, err := fmt.Fprintf(conn, "%s\r\n", line); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(conn, 8<<20))
	if err != nil {
		return nil, err
	}
	return parseWhois(string(body)), nil
}

func parseRIPE(body []byte) ([]Object, error) {
	var doc struct {
		Objects struct {
			Object []struct {
				Type       string `json:"type"`
				Attributes struct {
					Attribute []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"attribute"`
				} `json:"attributes"`
			} `json:"object"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	out := make([]Object, 0, len(doc.Objects.Object))
	for _, obj := range doc.Objects.Object {
		out = append(out, objectFromAttrs(obj.Type, attrMap(obj.Attributes.Attribute)))
	}
	return out, nil
}

func attrMap(attrs []struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}) [][2]string {
	out := make([][2]string, len(attrs))
	for i, a := range attrs {
		out[i] = [2]string{a.Name, a.Value}
	}
	return out
}

func parseWhois(text string) []Object {
	var out []Object
	var attrs [][2]string
	flush := func() {
		if len(attrs) == 0 {
			return
		}
		class := ""
		for _, a := range attrs {
			if a[0] == "as-set" || a[0] == "route-set" || a[0] == "route" || a[0] == "route6" || a[0] == "aut-num" {
				class = a[0]
				break
			}
		}
		if class != "" {
			out = append(out, objectFromAttrs(class, attrs))
		}
		attrs = nil
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "%") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		attrs = append(attrs, [2]string{strings.TrimSpace(name), strings.TrimSpace(value)})
	}
	flush()
	return out
}

func objectFromAttrs(class string, attrs [][2]string) Object {
	obj := Object{Class: class}
	var members []string
	for _, a := range attrs {
		switch a[0] {
		case "as-set", "route-set", "aut-num":
			if obj.Key == "" {
				obj.Key = a[1]
			}
		case "route", "route6":
			obj.Prefix = a[1]
			if obj.Key == "" {
				obj.Key = a[1]
			}
		case "origin":
			obj.Origin = a[1]
		case "members", "mp-members":
			members = append(members, splitMembers(a[1])...)
		}
	}
	obj.Members = members
	return obj
}

func splitMembers(raw string) []string {
	raw = strings.ReplaceAll(raw, ",", " ")
	var out []string
	for _, part := range strings.Fields(raw) {
		part = strings.Trim(part, ",")
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
