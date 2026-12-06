package peering

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// RIPEstat announced-prefixes is observation only. The stored prefix-list
// entries are the set being compared, for IRR, manual, and rpki_manual
// lists. RIPEstat's own IRR database is not queried, and
// as-routing-consistency is not called. Nothing is written back.

// RIPEStatHost is the only host a RIPEstat drift request may use.
const RIPEStatHost = "stat.ripe.net"

// RIPEStatFetchFunc loads one RIPEstat path. The caller supplies the path.
// The host stays stat.ripe.net.
type RIPEStatFetchFunc func(ctx context.Context, path string) ([]byte, error)

// ripeStatFetch replaces the live client in tests. Nil uses the network.
var ripeStatFetch RIPEStatFetchFunc

// SetRIPEStatFetch replaces the live RIPEstat client. Nil restores it.
// Tests that set it must not run in parallel with each other.
func SetRIPEStatFetch(fn RIPEStatFetchFunc) { ripeStatFetch = fn }

// DriftReport is the exact-prefix difference between RIPEstat announcements
// and the stored list. Both slices are empty, never null, when nothing differs.
type DriftReport struct {
	ASN               uint32   `json:"asn"`
	AnnouncedNotInIRR []string `json:"announced_not_in_irr"`
	IRRNotAnnounced   []string `json:"irr_not_announced"`
}

var driftASNumber = regexp.MustCompile(`^[Aa][Ss]([0-9]+)$`)

// DriftPrefixList compares RIPEstat announced prefixes with the stored
// entries of one list. asn nil or 0 means omitted: the AS-SET is used when
// it is AS plus digits. ge and le are ignored. Other families are dropped.
func DriftPrefixList(ctx context.Context, db *gorm.DB, id uint, asn *uint64) (*DriftReport, error) {
	list, err := getList(db, id)
	if err != nil {
		return nil, err
	}
	resolved, err := driftASN(list.ASSet, asn)
	if err != nil {
		return nil, err
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", id).Find(&entries).Error; err != nil {
		return nil, err
	}
	body, err := loadAnnounced(ctx, resolved)
	if err != nil {
		return nil, err
	}
	announced, err := decodeAnnounced(body)
	if err != nil {
		return nil, err
	}
	return compareDrift(list.Family, resolved, entries, announced), nil
}

func driftASN(asSet string, given *uint64) (uint32, error) {
	if given != nil && *given != 0 {
		if *given > math.MaxUint32 {
			return 0, statusErr(400, "asn is invalid")
		}
		return uint32(*given), nil
	}
	m := driftASNumber.FindStringSubmatch(strings.TrimSpace(asSet))
	if m == nil {
		return 0, statusErr(400, "drift needs an asn")
	}
	n, err := strconv.ParseUint(m[1], 10, 32)
	if err != nil || n == 0 {
		return 0, statusErr(400, "asn is invalid")
	}
	return uint32(n), nil
}

func compareDrift(family string, asn uint32, entries []models.PeeringPrefixEntry, announced []string) *DriftReport {
	stored := map[string]struct{}{}
	for _, entry := range entries {
		p, err := netip.ParsePrefix(strings.TrimSpace(entry.Prefix))
		if err != nil || v4v6(p) != family {
			continue
		}
		stored[p.String()] = struct{}{}
	}
	seen := map[string]struct{}{}
	for _, raw := range announced {
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil || v4v6(p) != family {
			continue
		}
		seen[p.String()] = struct{}{}
	}
	return &DriftReport{
		ASN:               asn,
		AnnouncedNotInIRR: diffPrefixes(seen, stored),
		IRRNotAnnounced:   diffPrefixes(stored, seen),
	}
}

func diffPrefixes(left, right map[string]struct{}) []string {
	out := make([]string, 0)
	for prefix := range left {
		if _, ok := right[prefix]; !ok {
			out = append(out, prefix)
		}
	}
	sort.Strings(out)
	return out
}

func announcedPath(asn uint32) string {
	return "/data/announced-prefixes/data.json?resource=AS" + strconv.FormatUint(uint64(asn), 10)
}

func loadAnnounced(ctx context.Context, asn uint32) ([]byte, error) {
	fetch := ripeStatFetch
	if fetch == nil {
		fetch = liveRIPEStat
	}
	body, err := fetch(ctx, announcedPath(asn))
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) {
			return nil, err
		}
		return nil, statusErr(502, "ripestat fetch failed")
	}
	return body, nil
}

func liveRIPEStat(ctx context.Context, path string) ([]byte, error) {
	req, err := ripeStatRequest(ctx, path)
	if err != nil {
		return nil, err
	}
	res, err := safeHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, statusErr(502, "ripestat status "+strconv.Itoa(res.StatusCode))
	}
	return body, nil
}

func ripeStatRequest(ctx context.Context, path string) (*http.Request, error) {
	if err := checkRIPEStatPath(path); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+RIPEStatHost+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func checkRIPEStatPath(path string) error {
	const prefix = "/data/announced-prefixes/data.json?resource=AS"
	if strings.Contains(path, "://") || strings.Contains(path, "..") {
		return errors.New("ripestat path refused")
	}
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok || rest == "" {
		return errors.New("ripestat path refused")
	}
	n, err := strconv.ParseUint(rest, 10, 32)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != rest {
		return errors.New("ripestat path refused")
	}
	return nil
}

func decodeAnnounced(body []byte) ([]string, error) {
	var env struct {
		Data struct {
			Prefixes []struct {
				Prefix string `json:"prefix"`
			} `json:"prefixes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, statusErr(400, "ripestat payload is invalid")
	}
	out := make([]string, 0, len(env.Data.Prefixes))
	for _, row := range env.Data.Prefixes {
		out = append(out, row.Prefix)
	}
	return out, nil
}
