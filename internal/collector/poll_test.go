package collector

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/collector/snmp"
	"github.com/abundo/factum2/internal/metrics"
	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type memWriter struct {
	mu      sync.Mutex
	samples []metrics.Sample
}

func (m *memWriter) WriteImport(_ context.Context, samples []metrics.Sample) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples = append(m.samples, samples...)
	return nil
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	return db
}

type scriptQuerier struct {
	walk map[string]map[int]snmp.Value
	get  map[string]snmp.Value
}

func (s *scriptQuerier) Close() error { return nil }

func (s *scriptQuerier) Walk(base string) (map[int]snmp.Value, error) {
	return s.walk[stringsTrimDot(base)], nil
}

func (s *scriptQuerier) Get(oids []string) (map[string]snmp.Value, error) {
	out := map[string]snmp.Value{}
	for _, oid := range oids {
		key := stringsTrimDot(oid)
		if v, ok := s.get[key]; ok {
			out[key] = v
		}
	}
	return out, nil
}

func stringsTrimDot(oid string) string {
	if len(oid) > 0 && oid[0] == '.' {
		return oid[1:]
	}
	return oid
}

func seedTarget(t *testing.T, db *gorm.DB, name, ip string, ifaceNames ...string) (models.Device, models.MonitorCheck, []models.Interface) {
	t.Helper()
	dev := models.Device{Name: name, PrimaryIPv4: ip + "/32", SNMPCommunity: "public", CfMonitorGrafana: true}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	var ifaces []models.Interface
	for _, n := range ifaceNames {
		iface := models.Interface{DeviceID: dev.ID, Name: n, Enabled: true}
		if err := db.Create(&iface).Error; err != nil {
			t.Fatal(err)
		}
		ifaces = append(ifaces, iface)
	}
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: dev.ID, Protocol: "snmp", Address: ip, Enabled: true}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	check := models.MonitorCheck{TargetID: target.ID, CheckType: "snmp_ifmib", IntervalSeconds: 60, TimeoutSeconds: 2, Enabled: true, Generation: 1, Config: "{}"}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.MonitorAssignment{CheckID: check.ID, CollectorID: "local", Epoch: 1, ConfigGeneration: 1}).Error; err != nil {
		t.Fatal(err)
	}
	return dev, check, ifaces
}

func TestPollerWritesResourceIDLabelsAndIfIndexRemap(t *testing.T) {
	db := testDB(t)
	_, _, ifaces := seedTarget(t, db, "r1", "10.1.1.1", "Ethernet1")
	iface := ifaces[0]

	w := &memWriter{}
	p := NewPoller(db, w, Options{
		CollectorID:  "local",
		SeriesBudget: 50,
		OpenSNMP: func(ctx context.Context, address, community string, timeout time.Duration) (snmp.Querier, error) {
			return &scriptQuerier{
				walk: map[string]map[int]snmp.Value{
					snmp.OIDIfName:  {7: {Text: "Ethernet1", IsText: true, OK: true}},
					snmp.OIDIfDescr: {7: {Text: "Ethernet1", IsText: true, OK: true}},
				},
				get: map[string]snmp.Value{
					snmp.OIDIfHCInOctets + ".7":  {U: 1000, OK: true},
					snmp.OIDIfHCOutOctets + ".7": {U: 2000, OK: true},
					snmp.OIDIfHighSpeed + ".7":   {U: 10000, OK: true},
					snmp.OIDIfOperStatus + ".7":  {U: 1, OK: true},
					snmp.OIDIfInErrors + ".7":    {U: 0, OK: true},
				},
			}, nil
		},
		Now: func() time.Time { return time.Unix(1700000000, 0).UTC() },
	})
	if err := p.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range w.samples {
		if s.Name == metrics.MetricTransmitBytesTotal && s.Labels["resource_id"] == metrics.ResourceLabel(iface.ID) {
			found = true
			if s.Value != 2000 {
				t.Fatalf("value %v", s.Value)
			}
		}
	}
	if !found {
		t.Fatalf("missing transmit sample in %+v", w.samples)
	}

	var m models.MonitorIfaceMap
	if err := db.Where("interface_id = ?", iface.ID).First(&m).Error; err != nil {
		t.Fatal(err)
	}
	if m.IfIndex != 7 {
		t.Fatalf("ifIndex map %+v", m)
	}

	p.opts.OpenSNMP = func(ctx context.Context, address, community string, timeout time.Duration) (snmp.Querier, error) {
		return &scriptQuerier{
			walk: map[string]map[int]snmp.Value{
				snmp.OIDIfName: {99: {Text: "Ethernet1", IsText: true, OK: true}},
			},
			get: map[string]snmp.Value{
				snmp.OIDIfHCInOctets + ".99":  {U: 1100, OK: true},
				snmp.OIDIfHCOutOctets + ".99": {U: 2100, OK: true},
				snmp.OIDIfHighSpeed + ".99":   {U: 10000, OK: true},
				snmp.OIDIfOperStatus + ".99":  {U: 1, OK: true},
				snmp.OIDIfInErrors + ".99":    {U: 0, OK: true},
			},
		}, nil
	}
	w.samples = nil
	if err := p.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("interface_id = ?", iface.ID).First(&m).Error; err != nil {
		t.Fatal(err)
	}
	if m.IfIndex != 99 {
		t.Fatalf("ifIndex after change %+v", m)
	}
	for _, s := range w.samples {
		if s.Name == metrics.MetricTransmitBytesTotal && s.Labels["resource_id"] != metrics.ResourceLabel(iface.ID) {
			t.Fatalf("resource_id changed: %v", s.Labels)
		}
	}
}

func TestPollerTimeout(t *testing.T) {
	db := testDB(t)
	_, check, _ := seedTarget(t, db, "r2", "10.2.2.2")
	w := &memWriter{}
	p := NewPoller(db, w, Options{
		OpenSNMP: func(ctx context.Context, address, community string, timeout time.Duration) (snmp.Querier, error) {
			return nil, context.DeadlineExceeded
		},
	})
	if err := p.RunOnce(context.Background()); err == nil {
		t.Fatal("expected timeout error")
	}
	var st models.MonitorCheckState
	if err := db.Where("check_id = ?", check.ID).First(&st).Error; err != nil {
		t.Fatal(err)
	}
	if st.State != "critical" {
		t.Fatalf("state %+v", st)
	}
}

func TestSeriesBudgetOverload(t *testing.T) {
	db := testDB(t)
	names := []string{"EthA", "EthB", "EthC", "EthD", "EthE"}
	_, _, ifaces := seedTarget(t, db, "r3", "10.3.3.3", names...)

	walk := map[string]map[int]snmp.Value{snmp.OIDIfName: {}}
	get := map[string]snmp.Value{}
	for i, iface := range ifaces {
		idx := i + 1
		walk[snmp.OIDIfName][idx] = snmp.Value{Text: iface.Name, IsText: true, OK: true}
		suf := "." + strconv.Itoa(idx)
		get[snmp.OIDIfHCInOctets+suf] = snmp.Value{U: 1, OK: true}
		get[snmp.OIDIfHCOutOctets+suf] = snmp.Value{U: 2, OK: true}
		get[snmp.OIDIfHighSpeed+suf] = snmp.Value{U: 100, OK: true}
		get[snmp.OIDIfOperStatus+suf] = snmp.Value{U: 1, OK: true}
		get[snmp.OIDIfInErrors+suf] = snmp.Value{U: 0, OK: true}
	}

	w := &memWriter{}
	p := NewPoller(db, w, Options{
		SeriesBudget: 3,
		OpenSNMP: func(ctx context.Context, address, community string, timeout time.Duration) (snmp.Querier, error) {
			return &scriptQuerier{walk: walk, get: get}, nil
		},
	})
	if err := p.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	dropped := false
	ifaceSeries := 0
	for _, s := range w.samples {
		if s.Name == metrics.MetricSelfSeriesDropped && s.Value > 0 {
			dropped = true
		}
		switch s.Name {
		case metrics.MetricReceiveBytesTotal, metrics.MetricTransmitBytesTotal,
			metrics.MetricSpeedBitsPerSecond, metrics.MetricOperUp, metrics.MetricReceiveErrorsTotal:
			ifaceSeries++
		}
	}
	if ifaceSeries > 3 {
		t.Fatalf("budget exceeded: %d iface series (%s)", ifaceSeries, fmt.Sprint(len(w.samples)))
	}
	if !dropped {
		t.Fatalf("expected drop counter in %+v", w.samples)
	}
}
