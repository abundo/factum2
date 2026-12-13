package alert

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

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

func boolPtr(v bool) *bool { return &v }

func seedCheck(t *testing.T, db *gorm.DB) (models.MonitorCheck, models.Device) {
	t.Helper()
	dev := models.Device{Name: "r1", Site: "lab-a", PrimaryIPv4: "10.0.0.1/32"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: dev.ID, Address: "10.0.0.1", Enabled: true}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	check := models.MonitorCheck{TargetID: target.ID, CheckType: "icmp", Enabled: true, Config: `{"host":"10.0.0.1"}`}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	return check, dev
}

func alertSettings(t *testing.T, db *gorm.DB, hardAfter int, notify bool) *models.Settings {
	t.Helper()
	s, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	s.NativeAlertsEnabled = boolPtr(true)
	s.NativeNotificationsEnabled = boolPtr(notify)
	s.AlertHardAfter = hardAfter
	s.AlertOKHardAfter = 1
	s.NotificationOwner = models.NotificationOwnerNative
	s.NotificationEmailTo = "ops@example.com"
	s.OutboxMaxAttempts = 2
	if err := db.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNoDuplicateActiveIncidentUnderReplay(t *testing.T) {
	db := testDB(t)
	check, dev := seedCheck(t, db)
	settings := alertSettings(t, db, 2, false)
	policy := PolicyFromSettings(settings)
	now := time.Now().UTC()
	obs := Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "local", State: "critical", Message: "down", ObservedAt: now, Site: "lab-a",
	}
	if _, err := ApplyObservation(context.Background(), db, obs, policy); err != nil {
		t.Fatal(err)
	}
	r, err := ApplyObservation(context.Background(), db, obs, policy)
	if err != nil {
		t.Fatal(err)
	}
	if r.IncidentAction != "open" || r.IncidentID == 0 {
		t.Fatalf("expected open, got %+v", r)
	}
	for i := 0; i < 5; i++ {
		obs.ObservedAt = now.Add(time.Duration(i+1) * time.Second)
		if _, err := ApplyObservation(context.Background(), db, obs, policy); err != nil {
			t.Fatal(err)
		}
	}
	fp := Fingerprint(check.ID, "icmp", "device", dev.ID, "local")
	var n int64
	if err := db.Model(&models.MonitorIncident{}).
		Where("fingerprint = ? AND status IN ?", fp, []string{models.IncidentOpen, models.IncidentAcked}).
		Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("active incidents = %d, want 1", n)
	}
}

func TestRecoveryAckSilenceAndOutboxFailure(t *testing.T) {
	db := testDB(t)
	check, dev := seedCheck(t, db)
	settings := alertSettings(t, db, 1, true)
	policy := PolicyFromSettings(settings)
	now := time.Now().UTC()

	r, err := ApplyObservation(context.Background(), db, Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "local", State: "critical", Message: "down", ObservedAt: now, Site: "lab-a",
	}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if r.IncidentAction != "open" {
		t.Fatalf("%+v", r)
	}
	var pending int64
	db.Model(&models.MonitorOutbox{}).Where("status = ?", models.OutboxPending).Count(&pending)
	if pending < 1 {
		t.Fatalf("expected PROBLEM outbox, got %d", pending)
	}

	inc, err := AckIncident(context.Background(), db, r.IncidentID, "alice", "looking", now.Add(time.Minute), policy)
	if err != nil {
		t.Fatal(err)
	}
	if inc.Status != models.IncidentAcked || inc.AckedBy != "alice" || inc.AckReason != "looking" {
		t.Fatalf("%+v", inc)
	}

	if err := CreateSilence(context.Background(), db, &models.MonitorSilence{
		ScopeKind: models.SilenceScopeResource, ResourceKind: "device", ResourceID: dev.ID,
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(2 * time.Hour), Reason: "window", Author: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	var before int64
	db.Model(&models.MonitorOutbox{}).Count(&before)
	rr, err := ApplyObservation(context.Background(), db, Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "local", State: "ok", Message: "up", ObservedAt: now.Add(2 * time.Minute), Site: "lab-a",
	}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if rr.IncidentAction != "resolve" {
		t.Fatalf("%+v", rr)
	}
	var after int64
	db.Model(&models.MonitorOutbox{}).Count(&after)
	if after != before {
		t.Fatalf("silence should suppress recovery enqueue: before=%d after=%d", before, after)
	}

	row := models.MonitorOutbox{
		EventType: models.OutboxEventProblem, Channel: models.OutboxChannelWebhook,
		IncidentID: r.IncidentID, Fingerprint: Fingerprint(check.ID, "icmp", "device", dev.ID, "local"),
		Payload: "{}", DeliveryKey: "test-dead-1", AvailableAt: now, Status: models.OutboxPending,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	fail := func(ctx context.Context, row models.MonitorOutbox, settings *models.Settings) error {
		return fmt.Errorf("boom")
	}
	settings.NotificationWebhookURL = "http://127.0.0.1:9/hook"
	_, _, dead, err := ClaimAndDeliver(context.Background(), db, settings, "w1", 10, fail, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, dead2, err := ClaimAndDeliver(context.Background(), db, settings, "w1", 10, fail, now.Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if dead+dead2 < 1 {
		t.Fatalf("expected dead letter, dead=%d dead2=%d", dead, dead2)
	}
	deadRows, err := ListDeadLetters(context.Background(), db, 10)
	if err != nil || len(deadRows) < 1 {
		t.Fatalf("dead letters: %v %#v", err, deadRows)
	}
}

func TestCollectorStaleDoesNotNotifyAsDown(t *testing.T) {
	db := testDB(t)
	check, dev := seedCheck(t, db)
	settings := alertSettings(t, db, 1, true)
	policy := PolicyFromSettings(settings)
	now := time.Now().UTC()

	if _, err := ApplyObservation(context.Background(), db, Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "site-b", State: "ok", Message: "up", ObservedAt: now, Site: "lab-a",
	}, policy); err != nil {
		t.Fatal(err)
	}
	n, err := MarkPerspectiveStale(context.Background(), db, "site-b", "", now.Add(time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("stale n=%d err=%v", n, err)
	}
	var outbox int64
	db.Model(&models.MonitorOutbox{}).Count(&outbox)
	if outbox != 0 {
		t.Fatalf("stale must not enqueue PROBLEM, outbox=%d", outbox)
	}
	var inc int64
	db.Model(&models.MonitorIncident{}).Count(&inc)
	if inc != 0 {
		t.Fatalf("stale must not open incident, incidents=%d", inc)
	}
	r, err := ApplyObservation(context.Background(), db, Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "site-b", State: "stale", Message: "lost", ObservedAt: now.Add(2 * time.Minute),
		Site: "lab-a", ForceHard: true,
	}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if r.IncidentAction != "" {
		t.Fatalf("unexpected incident action %q", r.IncidentAction)
	}
	db.Model(&models.MonitorOutbox{}).Count(&outbox)
	if outbox != 0 {
		t.Fatalf("force stale notify storm: %d", outbox)
	}
}

func TestDualRunOwnerCutover(t *testing.T) {
	on := true
	s := &models.Settings{
		NativeNotificationsEnabled: &on,
		NotificationOwner:          models.NotificationOwnerIcinga,
		NotificationCutoverSites:   "lab-a, lab-b",
	}
	if !NativeOwnsNotifications(s, "lab-a", nil) {
		t.Fatal("cutover site should be native-owned")
	}
	if NativeOwnsNotifications(s, "prod-z", nil) {
		t.Fatal("non-cutover must stay icinga")
	}
	s.NotificationCutoverSites = ""
	if NativeOwnsNotifications(s, "lab-a", nil) {
		t.Fatal("empty cutover + owner=icinga → native must not own")
	}
	s.NotificationOwner = models.NotificationOwnerNative
	if !NativeOwnsNotifications(s, "anywhere", nil) {
		t.Fatal("owner=native with empty cutover owns all")
	}
}

func TestHysteresisSoftHard(t *testing.T) {
	db := testDB(t)
	check, dev := seedCheck(t, db)
	settings := alertSettings(t, db, 3, false)
	settings.AlertOKHardAfter = 2
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	policy := PolicyFromSettings(settings)
	now := time.Now().UTC()
	obs := Observation{
		CheckID: check.ID, CheckType: "icmp", ResourceKind: "device", ResourceID: dev.ID,
		PerspectiveID: "local", State: "critical", Message: "x", ObservedAt: now, Site: "lab-a",
	}
	r1, _ := ApplyObservation(context.Background(), db, obs, policy)
	if r1.HardChanged {
		t.Fatalf("soft1 should not hard yet: %+v", r1)
	}
	obs.ObservedAt = now.Add(time.Second)
	r2, _ := ApplyObservation(context.Background(), db, obs, policy)
	if r2.HardChanged {
		t.Fatalf("soft2 should not hard yet: %+v", r2)
	}
	obs.ObservedAt = now.Add(2 * time.Second)
	r3, _ := ApplyObservation(context.Background(), db, obs, policy)
	if !r3.HardChanged || r3.HardState != "critical" || r3.IncidentAction != "open" {
		t.Fatalf("soft3 should hard open: %+v", r3)
	}
}
