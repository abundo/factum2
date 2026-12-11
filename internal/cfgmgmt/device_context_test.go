package cfgmgmt

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestDeviceConfigContextInTemplate(t *testing.T) {
	dev := &models.Device{
		Name: "ab1-sowdm-sc1",
		ConfigContext: json.RawMessage(`{
			"netconf": {"port": 2022},
			"snmp": {"community_ro": "lab"}
		}`),
	}
	lines, err := Render(nil, `port {{ .Device.ConfigContext.netconf.port }} community {{ .Device.ConfigContext.snmp.community_ro }}`, "", BaselineRenderData{
		Device: DCIMFromDevice(dev),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(lines, "\n")
	if got != "port 2022 community lab" {
		t.Fatalf("rendered %q", got)
	}
}

func TestDeviceConfigContextEmpty(t *testing.T) {
	if len(DCIMFromDevice(&models.Device{Name: "sw"}).ConfigContext) != 0 {
		t.Fatal("missing context should be an empty map")
	}
}
