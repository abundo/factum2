package inventory

import (
	"testing"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
)

func TestAttachServicesSkipsMissingAndDoesNotDuplicate(t *testing.T) {
	db := testDB(t)
	dev := models.Device{Name: "pe1", CfSource: "factum"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	parent := models.Interface{DeviceID: dev.ID, Name: "Ethernet1"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	sub := models.Interface{DeviceID: dev.ID, Name: "Ethernet1.10", ParentInterfaceID: parent.ID}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	svc := models.Service{ServiceID: "CN00015", ServiceType: "ELINE"}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	links := []ServiceLink{{ServiceID: "CN00015", Interfaces: []string{"Ethernet1.10"}}}
	if err := AttachServices(db, dev.ID, links); err != nil {
		t.Fatal(err)
	}
	if err := AttachServices(db, dev.ID, append(links, ServiceLink{ServiceID: "CN00999", Interfaces: []string{"Ethernet1"}})); err != nil {
		t.Fatal(err)
	}
	var eps []models.ServiceEndpoint
	if err := db.Where("service_id = ?", svc.ID).Find(&eps).Error; err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 {
		t.Fatalf("endpoints = %d, want 1", len(eps))
	}
	if eps[0].InterfaceID != parent.ID || eps[0].DeviceID != dev.ID {
		t.Fatalf("endpoint = %+v", eps[0])
	}
	if cfgmgmt.VLANFromFields(eps[0].Fields) != 10 {
		t.Fatalf("vlan = %d, want 10", cfgmgmt.VLANFromFields(eps[0].Fields))
	}
	var services int64
	if err := db.Model(&models.Service{}).Count(&services).Error; err != nil {
		t.Fatal(err)
	}
	if services != 1 {
		t.Fatalf("services = %d, want 1 (unknown id must not create a row)", services)
	}
	var got models.Service
	if err := db.First(&got, svc.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.L2VPNNetboxID != 0 {
		t.Fatalf("L2VPNNetboxID = %d, want 0", got.L2VPNNetboxID)
	}
}
