package peering

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// PeeringDBHost is the only host a PeeringDB request may use.
const PeeringDBHost = "www.peeringdb.com"

// FetchFunc loads one PeeringDB path, such as /api/netixlan?ixlan_id=1.
// The caller supplies the path. The host stays www.peeringdb.com.
type FetchFunc func(ctx context.Context, path string) ([]byte, error)

// peeringDBFetch replaces the live client in tests. Nil uses the network.
var peeringDBFetch FetchFunc

// SetPeeringDBFetch replaces the live PeeringDB client. Nil restores it.
func SetPeeringDBFetch(fn FetchFunc) { peeringDBFetch = fn }

type netRecord struct {
	ASN           int64  `json:"asn"`
	Name          string `json:"name"`
	InfoPrefixes4 int    `json:"info_prefixes4"`
	InfoPrefixes6 int    `json:"info_prefixes6"`
	IRRASSet      string `json:"irr_as_set"`
}

type netixlanRecord struct {
	ID          int64  `json:"id"`
	ASN         int64  `json:"asn"`
	IXID        int64  `json:"ix_id"`
	IXLANID     int64  `json:"ixlan_id"`
	IPAddr4     string `json:"ipaddr4"`
	IPAddr6     string `json:"ipaddr6"`
	Speed       int    `json:"speed"`
	Operational bool   `json:"operational"`
}

type pdbEnvelope struct {
	Data json.RawMessage `json:"data"`
}

// prefixSuggestion is the max-prefix hint from a net record. It is not a
// prefix list and it is not copied onto a session by accept.
type prefixSuggestion struct {
	V4 int
	V6 int
}

var (
	suggestMu   sync.Mutex
	suggestions = map[int64]prefixSuggestion{}
)

// Candidate is a stored suggestion plus the max-prefix hint for its ASN.
type Candidate struct {
	models.PeeringCandidate
	SuggestedMaxPrefix4 int `json:"suggested_max_prefix4"`
	SuggestedMaxPrefix6 int `json:"suggested_max_prefix6"`
}

// Refresh reads PeeringDB for every imported IX LAN and writes candidates.
// A net record contributes a max-prefix hint only. It does not write a
// prefix list or a session.
func Refresh(ctx context.Context, db *gorm.DB, apiKey string) (int, error) {
	fetch := peeringDBFetch
	if fetch == nil {
		fetch = livePeeringDB(apiKey)
	}
	var lans []models.PeeringIXLAN
	if err := db.Where("peeringdb_ixlan_id IS NOT NULL AND peeringdb_ixlan_id > 0").Find(&lans).Error; err != nil {
		return 0, err
	}
	var ixlanRows []netixlanRecord
	seenASN := map[int64]struct{}{}
	for _, lan := range lans {
		if lan.PeeringDBIXLANID == nil {
			continue
		}
		body, err := fetch(ctx, "/api/netixlan?ixlan_id="+strconv.FormatInt(*lan.PeeringDBIXLANID, 10))
		if err != nil {
			return 0, redactKey(err, apiKey)
		}
		rows, err := decodeNetixlan(body)
		if err != nil {
			return 0, err
		}
		ixlanRows = append(ixlanRows, rows...)
		for _, row := range rows {
			if row.ASN > 0 {
				seenASN[row.ASN] = struct{}{}
			}
		}
	}
	var nets []netRecord
	for asn := range seenASN {
		body, err := fetch(ctx, "/api/net?asn="+strconv.FormatInt(asn, 10))
		if err != nil {
			return 0, redactKey(err, apiKey)
		}
		rows, err := decodeNets(body)
		if err != nil {
			return 0, err
		}
		nets = append(nets, rows...)
	}
	return Ingest(db, nets, ixlanRows)
}

// Ingest writes candidates from an already fetched PeeringDB payload.
// nets are suggestions. netixlan rows are the candidates. Neither path
// inserts peering_prefix_entry or a session.
func Ingest(db *gorm.DB, nets []netRecord, rows []netixlanRecord) (int, error) {
	for _, net := range nets {
		if net.ASN < 1 {
			continue
		}
		suggestMu.Lock()
		suggestions[net.ASN] = prefixSuggestion{V4: net.InfoPrefixes4, V6: net.InfoPrefixes6}
		suggestMu.Unlock()
	}
	own, err := localASNSet(db)
	if err != nil {
		return 0, err
	}
	written := 0
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if row.ID < 1 || row.ASN < 1 {
				continue
			}
			if _, skip := own[row.ASN]; skip {
				continue
			}
			addr4 := strings.TrimSpace(row.IPAddr4)
			addr6 := strings.TrimSpace(row.IPAddr6)
			if addr4 == "" && addr6 == "" {
				continue
			}
			var ixID *uint
			if row.IXLANID > 0 {
				var lan models.PeeringIXLAN
				err := tx.Where("peeringdb_ixlan_id = ?", row.IXLANID).First(&lan).Error
				if err == nil {
					id := lan.IXID
					ixID = &id
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			var ixlanID *int64
			if row.IXLANID > 0 {
				id := row.IXLANID
				ixlanID = &id
			}
			var cur models.PeeringCandidate
			err := tx.Where("netixlan_id = ?", row.ID).First(&cur).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				cur = models.PeeringCandidate{
					NetixlanID:  row.ID,
					ASN:         row.ASN,
					IXID:        ixID,
					IXLANID:     ixlanID,
					IPAddr4:     addr4,
					IPAddr6:     addr6,
					Speed:       row.Speed,
					Operational: row.Operational,
					State:       "proposed",
				}
				if err := tx.Create(&cur).Error; err != nil {
					return err
				}
				written++
				continue
			}
			if err != nil {
				return err
			}
			cur.ASN = row.ASN
			cur.IXID = ixID
			cur.IXLANID = ixlanID
			cur.IPAddr4 = addr4
			cur.IPAddr6 = addr6
			cur.Speed = row.Speed
			cur.Operational = row.Operational
			if cur.State == "" {
				cur.State = "proposed"
			}
			if err := tx.Save(&cur).Error; err != nil {
				return err
			}
			written++
		}
		return nil
	})
	return written, err
}

// ListCandidates returns suggestions. Suggested max-prefix is a hint from
// the last ingest in this process, not a stored prefix.
func ListCandidates(db *gorm.DB) ([]Candidate, error) {
	var rows []models.PeeringCandidate
	if err := db.Order("asn, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Candidate, len(rows))
	suggestMu.Lock()
	defer suggestMu.Unlock()
	for i := range rows {
		hint := suggestions[rows[i].ASN]
		out[i] = Candidate{
			PeeringCandidate:    rows[i],
			SuggestedMaxPrefix4: hint.V4,
			SuggestedMaxPrefix6: hint.V6,
		}
	}
	return out, nil
}

// AcceptInput picks where the disabled session is attached. The local
// address comes from an attachment that already exists for that port.
type AcceptInput struct {
	DeviceID    uint
	InterfaceID uint
	TableID     uint
}

// AcceptCandidate creates one disabled session per address family on the
// candidate. It does not apply and it does not copy prefixes.
func AcceptCandidate(db *gorm.DB, id uint, in AcceptInput) ([]models.PeeringSession, error) {
	var created []models.PeeringSession
	err := db.Transaction(func(tx *gorm.DB) error {
		var cand models.PeeringCandidate
		if err := tx.First(&cand, id).Error; err != nil {
			return notFound(err, "candidate not found")
		}
		if cand.State != "proposed" {
			return statusErr(409, "candidate is not proposed")
		}
		if cand.IXLANID == nil {
			return statusErr(400, "ix is not imported")
		}
		var lan models.PeeringIXLAN
		err := tx.Where("peeringdb_ixlan_id = ?", *cand.IXLANID).First(&lan).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return statusErr(400, "ix is not imported")
		}
		if err != nil {
			return err
		}
		var att models.PeeringIXAttachment
		err = tx.Where("device_id = ? AND interface_id = ? AND ix_lan_id = ?", in.DeviceID, in.InterfaceID, lan.ID).
			First(&att).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return statusErr(400, "ix attachment is missing")
		}
		if err != nil {
			return err
		}
		table, err := GetTable(tx, in.TableID)
		if err != nil {
			return err
		}
		if table.DeviceID != in.DeviceID {
			return statusErr(400, "table device does not match the attachment")
		}
		type pair struct {
			family string
			ip     string
		}
		var pairs []pair
		if cand.IPAddr4 != "" {
			pairs = append(pairs, pair{"ipv4", cand.IPAddr4})
		}
		if cand.IPAddr6 != "" {
			pairs = append(pairs, pair{"ipv6", cand.IPAddr6})
		}
		if len(pairs) == 0 {
			return statusErr(400, "candidate has no peer address")
		}
		off := false
		asn := cand.ASN
		for _, item := range pairs {
			row, err := CreateSession(tx, SessionInput{
				TableID:        table.ID,
				Kind:           "ix",
				IXAttachmentID: &att.ID,
				Family:         item.family,
				PeerIP:         item.ip,
				RemoteASN:      &asn,
				Enabled:        &off,
			})
			if err != nil {
				return err
			}
			if err := tx.Model(&models.PeeringSession{}).Where("id = ?", row.ID).
				Update("peeringdb_netixlan_id", cand.NetixlanID).Error; err != nil {
				return err
			}
			row.PeeringDBNetixlan = &cand.NetixlanID
			created = append(created, *row)
		}
		if err := tx.Model(&cand).Update("state", "accepted").Error; err != nil {
			return err
		}
		return nil
	})
	return created, err
}

// DismissCandidate marks a proposed suggestion dismissed. It does not
// delete a session and it does not dial.
func DismissCandidate(db *gorm.DB, id uint) error {
	var cand models.PeeringCandidate
	if err := db.First(&cand, id).Error; err != nil {
		return notFound(err, "candidate not found")
	}
	if cand.State != "proposed" {
		return statusErr(409, "candidate is not proposed")
	}
	return db.Model(&cand).Update("state", "dismissed").Error
}

func localASNSet(db *gorm.DB) (map[int64]struct{}, error) {
	var rows []models.PeeringLocalAS
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[int64]struct{}{}
	for _, row := range rows {
		out[row.ASN] = struct{}{}
	}
	return out, nil
}

func decodeNets(body []byte) ([]netRecord, error) {
	var env pdbEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, statusErr(400, "peeringdb payload is invalid")
	}
	if len(env.Data) == 0 {
		return nil, nil
	}
	var rows []netRecord
	if err := json.Unmarshal(env.Data, &rows); err != nil {
		return nil, statusErr(400, "peeringdb payload is invalid")
	}
	return rows, nil
}

func decodeNetixlan(body []byte) ([]netixlanRecord, error) {
	var env pdbEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, statusErr(400, "peeringdb payload is invalid")
	}
	if len(env.Data) == 0 {
		return nil, nil
	}
	var rows []netixlanRecord
	if err := json.Unmarshal(env.Data, &rows); err != nil {
		return nil, statusErr(400, "peeringdb payload is invalid")
	}
	return rows, nil
}

func redactKey(err error, apiKey string) error {
	msg := err.Error()
	if apiKey != "" && strings.Contains(msg, apiKey) {
		msg = "peeringdb fetch failed"
	}
	return statusErr(502, msg)
}

func livePeeringDB(apiKey string) FetchFunc {
	return func(ctx context.Context, path string) ([]byte, error) {
		req, err := peeringDBRequest(ctx, apiKey, path)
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
			return nil, errors.New("peeringdb status " + strconv.Itoa(res.StatusCode))
		}
		return body, nil
	}
}

func peeringDBRequest(ctx context.Context, apiKey, path string) (*http.Request, error) {
	if !strings.HasPrefix(path, "/api/") || strings.Contains(path, "://") || strings.Contains(path, "..") {
		return nil, errors.New("peeringdb path refused")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+PeeringDBHost+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Api-Key "+apiKey)
	}
	return req, nil
}
