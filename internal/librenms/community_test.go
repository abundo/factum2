package librenms

import (
	"testing"

	"github.com/abundo/factum2/models"
)

func TestDeviceCommunities(t *testing.T) {
	global := "public\nother"
	if got := deviceCommunities(nil, global); len(got) != 2 || got[0] != "public" || got[1] != "other" {
		t.Fatalf("global = %#v", got)
	}
	device := &models.Device{SNMPCommunity: " from-netbox "}
	got := deviceCommunities(device, global)
	if len(got) != 1 || got[0] != "from-netbox" {
		t.Fatalf("device = %#v", got)
	}
	if got := deviceCommunities(&models.Device{}, global); len(got) != 2 {
		t.Fatalf("empty device community = %#v", got)
	}
}
