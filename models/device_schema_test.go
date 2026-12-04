package models

import (
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

func TestDeviceVCPUsColumn(t *testing.T) {
	parsed, err := schema.Parse(&Device{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	field := parsed.LookUpField("VCPUs")
	if field == nil {
		t.Fatal("VCPUs field missing")
	}
	if field.DBName != "vcpus" {
		t.Fatalf("VCPUs column %q, want vcpus", field.DBName)
	}
}
