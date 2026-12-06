package peering

import (
	"errors"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// Built-in manual lists. They are not attached to a session or a
// relationship. The ranges are IANA special-purpose registrations
// (RFC 6890 style). Deprecated 2001:10::/28 is omitted. 0/0 and ::/0
// are omitted because a default route is rejected on entry write.
// goose 00059 inserts the same prefixes with an empty hash. This
// function fills that hash when the rows still match, and it inserts
// the lists on SQLite, where goose does not run.

var bogonV4 = []string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
}

var bogonV6 = []string{
	"::/128",
	"::1/128",
	"::ffff:0.0.0.0/96",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"100::/64",
	"2001::/32",
	"2001:2::/48",
	"2001:db8::/32",
	"2002::/16",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
}

// BogonPrefixes returns the built-in IPv4 prefixes, then the IPv6 ones.
func BogonPrefixes() []string {
	out := make([]string, 0, len(bogonV4)+len(bogonV6))
	out = append(out, bogonV4...)
	out = append(out, bogonV6...)
	return out
}

// EnsureBogons inserts bogon-v4 and bogon-v6 when those names are
// missing. An existing list is left alone, including an operator edit.
// A list whose hash is still empty and whose entries are exactly the
// built-in set gets that hash and count filled in.
func EnsureBogons(db *gorm.DB) error {
	specs := []bogonSpec{
		{name: "bogon-v4", family: "ipv4", maxLen: 32, prefixes: bogonV4},
		{name: "bogon-v6", family: "ipv6", maxLen: 128, prefixes: bogonV6},
	}
	for i := range specs {
		if err := ensureBogon(db, specs[i]); err != nil {
			return err
		}
	}
	return nil
}

type bogonSpec struct {
	name     string
	family   string
	maxLen   int
	prefixes []string
}

func ensureBogon(db *gorm.DB, spec bogonSpec) error {
	var row models.PeeringPrefixList
	err := db.Where("name = ?", spec.name).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return insertBogon(db, spec)
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(row.AcceptedHash) != "" {
		return nil
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		return err
	}
	if !bogonEntriesMatch(spec.prefixes, entries) {
		return nil
	}
	hash, count := hashEntries(prefixesToParsed(spec.prefixes))
	return db.Model(&row).Updates(map[string]any{
		"accepted_hash":  hash,
		"accepted_count": count,
	}).Error
}

func insertBogon(db *gorm.DB, spec bogonSpec) error {
	return db.Transaction(func(tx *gorm.DB) error {
		row := models.PeeringPrefixList{
			Name:   spec.name,
			Family: spec.family,
			Origin: "manual",
			MaxLen: spec.maxLen,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		parsed := prefixesToParsed(spec.prefixes)
		for i, e := range parsed {
			entry := models.PeeringPrefixEntry{
				ListID: row.ID,
				Prefix: e.prefix,
				Seq:    (i + 1) * 10,
				Source: "manual",
			}
			if err := tx.Create(&entry).Error; err != nil {
				return err
			}
		}
		hash, count := hashEntries(parsed)
		return tx.Model(&row).Updates(map[string]any{
			"accepted_hash":  hash,
			"accepted_count": count,
		}).Error
	})
}

func prefixesToParsed(prefixes []string) []parsedEntry {
	out := make([]parsedEntry, len(prefixes))
	for i, p := range prefixes {
		out[i] = parsedEntry{prefix: p, seq: (i + 1) * 10}
	}
	return out
}

func bogonEntriesMatch(want []string, entries []models.PeeringPrefixEntry) bool {
	if len(entries) != len(want) {
		return false
	}
	got := map[string]bool{}
	for _, e := range entries {
		if e.GE != nil || e.LE != nil {
			return false
		}
		got[e.Prefix] = true
	}
	if len(got) != len(want) {
		return false
	}
	for _, p := range want {
		if !got[p] {
			return false
		}
	}
	return true
}
