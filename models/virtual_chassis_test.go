package models

import (
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

func TestVirtualChassisTableIsUnpluralized(t *testing.T) {
	parsed, err := schema.Parse(&VirtualChassis{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Table != "virtual_chassis" {
		t.Fatalf("table %q, want virtual_chassis", parsed.Table)
	}
}
