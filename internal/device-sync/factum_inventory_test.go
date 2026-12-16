package devicesync

import (
	"strconv"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/models"
)

type recordingInventory struct {
	applied []uint
	cables  [][4]string
	links   []ServiceLink
}

func (r *recordingInventory) ApplyDevice(deviceID uint, _ []drivers.Interface, _ string) error {
	r.applied = append(r.applied, deviceID)
	return nil
}

func (r *recordingInventory) EnsureCableByName(deviceA uint, nameA string, deviceB uint, nameB string) error {
	r.cables = append(r.cables, [4]string{
		strconv.FormatUint(uint64(deviceA), 10), nameA,
		strconv.FormatUint(uint64(deviceB), 10), nameB,
	})
	return nil
}

func (r *recordingInventory) AttachServices(_ uint, links []ServiceLink) error {
	r.links = append(r.links, links...)
	return nil
}

func TestSyncWithoutNetboxWritesFactumInventory(t *testing.T) {
	fake := newFakeNetboxAPI()
	fakeFactum := newFakeFactumAPI()
	remote := &models.Device{Name: "sw2"}
	remote.ID = 6
	fakeFactum.devices["sw2"] = remote
	ds, _ := newTestDeviceSync(fake, fakeFactum, nil)
	ds.nb = nil
	inv := &recordingInventory{}
	ds.opts.Inventory = inv

	cfg := drivers.NewDeviceConfig()
	cfg.Interfaces = []*drivers.Interface{{Name: "Ethernet1"}}
	cfg.ELINEs = map[string]*drivers.ELINE{
		"CN00015": {Name: "CN00015", Conn1: &drivers.Interface{Name: "Ethernet1.10"}, Conn2: &drivers.Pseudowire{PWID: 1}},
	}
	local := &models.Device{Name: "sw1", CfSource: "netbox", NetboxID: 9}
	local.ID = 5
	ds.pairs = []devicePair{{
		nbDevice: local,
		config:   cfg,
		driver: &fakeDriver{neighbors: []*drivers.Neighbor{
			{LocalInterface: "Ethernet1", RemoteName: "sw2", RemoteInterface: "Ethernet2"},
			{LocalInterface: "Ethernet3", RemoteName: "ghost", RemoteInterface: "Ethernet1"},
		}},
	}}

	ds.syncConnections(&ds.pairs[0])
	if err := ds.applyFactum(); err != nil {
		t.Fatal(err)
	}
	if len(fake.createdCables) != 0 {
		t.Fatalf("netbox cables = %v", fake.createdCables)
	}
	if len(inv.applied) != 1 || inv.applied[0] != 5 {
		t.Fatalf("applied = %v", inv.applied)
	}
	if len(inv.cables) != 1 || inv.cables[0] != [4]string{"5", "Ethernet1", "6", "Ethernet2"} {
		t.Fatalf("cables = %v", inv.cables)
	}
	if len(inv.links) != 1 || inv.links[0].ServiceID != "CN00015" {
		t.Fatalf("links = %+v", inv.links)
	}
	if local.CfSource != "netbox" || local.NetboxID != 9 {
		t.Fatalf("device-sync changed ownership: %+v", local)
	}
}

func TestSyncWithNetboxStillCablesBothSides(t *testing.T) {
	fake := newFakeNetboxAPI()
	fakeFactum := newFakeFactumAPI()
	remote := &models.Device{NetboxID: 2, Name: "sw2", Interfaces: []models.Interface{
		{NetboxID: 200, Name: "Ethernet2"},
	}}
	remote.ID = 6
	fakeFactum.devices["sw2"] = remote
	ds, _ := newTestDeviceSync(fake, fakeFactum, nil)
	inv := &recordingInventory{}
	ds.opts.Inventory = inv
	local := &models.Device{NetboxID: 1, Name: "sw1", CfSource: "netbox", Interfaces: []models.Interface{
		{NetboxID: 100, Name: "Ethernet1"},
	}}
	local.ID = 5
	pair := &devicePair{
		nbDevice: local,
		config:   drivers.NewDeviceConfig(),
		driver: &fakeDriver{neighbors: []*drivers.Neighbor{
			{LocalInterface: "Ethernet1", RemoteName: "sw2", RemoteInterface: "Ethernet2"},
		}},
	}
	ds.syncConnections(pair)
	ds.pairs = []devicePair{*pair}
	if err := ds.applyFactum(); err != nil {
		t.Fatal(err)
	}
	if len(fake.createdCables) != 1 || fake.createdCables[0] != [2]uint{100, 200} {
		t.Fatalf("netbox cables = %v", fake.createdCables)
	}
	if len(inv.cables) != 1 {
		t.Fatalf("factum cables = %v", inv.cables)
	}
	if local.CfSource != "netbox" || local.NetboxID != 1 {
		t.Fatalf("ownership changed: %+v", local)
	}
}
