package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

func TestApiDeviceCreateAssignsAddressesAndPrimary(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	mfr := models.Manufacturer{Name: "Cisco", Slug: "cisco"}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "ASR", Slug: "asr"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Loopback0", Type: "virtual"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Ethernet1", Type: "1000base-t"}).Error; err != nil {
		t.Fatal(err)
	}
	ns, err := ipam.CreateNamespace(db, "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := ipam.Allocate(db, ns.ID, ns.VRFs[0].ID, "172.25.250.0/24", "loopback", ipam.PrefixDHCP{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.Allocate(db, ns.ID, ns.VRFs[0].ID, "10.0.0.0/30", "link", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodPost, "/api/device", models.DeviceCreateDTO{
		Name:         "edge-1",
		DeviceTypeID: dt.ID,
		Status:       "active",
		Interfaces: []models.DeviceInterfaceInput{
			{
				Name: "Loopback0",
				Addresses: []models.DeviceAddressInput{{
					Address: "172.25.250.1/32", PrefixID: pfx.ID, Primary: true,
				}},
			},
			{
				Name: "Ethernet1",
				Addresses: []models.DeviceAddressInput{{
					Address: "10.0.0.1/30",
				}},
			},
		},
	}, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created models.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.NetboxID != 0 || created.CfSource != "factum" {
		t.Fatalf("local device = %+v", created)
	}
	if created.PrimaryIPv4 != "172.25.250.1/32" || created.PrimaryIPv4ID == 0 {
		t.Fatalf("primary = %q id=%d", created.PrimaryIPv4, created.PrimaryIPv4ID)
	}
	var n int64
	if err := db.Model(&models.Address{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("addresses = %d", n)
	}
}

func TestApiDeviceCreateInNetbox(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	fake := &deviceCreateNetboxFake{}
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = srv.URL
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	mfr := models.Manufacturer{Name: "Cisco", Slug: "cisco", NetboxID: 3}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "ASR", Slug: "asr", NetboxID: 9}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Loopback0", Type: "virtual"}).Error; err != nil {
		t.Fatal(err)
	}
	site := models.Site{Name: "STO", Source: models.SiteSourceNetbox, NetboxKind: models.SiteNetboxKindSite, NetboxID: 4}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.DeviceRole{Name: "Router", Slug: "router", Source: "netbox", NetboxID: 6}).Error; err != nil {
		t.Fatal(err)
	}
	ns, err := ipam.CreateNamespace(db, "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := ipam.Allocate(db, ns.ID, ns.VRFs[0].ID, "172.25.250.0/24", "loopback", ipam.PrefixDHCP{})
	if err != nil {
		t.Fatal(err)
	}

	body := models.DeviceCreateDTO{
		Name:           "edge-1",
		DeviceTypeID:   dt.ID,
		SiteID:         site.ID,
		Role:           "Router",
		Status:         "active",
		CreateInNetbox: true,
		Interfaces: []models.DeviceInterfaceInput{{
			Name: "Loopback0",
			Addresses: []models.DeviceAddressInput{{
				Address: "172.25.250.1/32", PrefixID: pfx.ID, Primary: true,
			}},
		}},
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/device", body, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created models.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.NetboxID == 0 || created.CfSource != "netbox" || created.PrimaryIPv4 != "172.25.250.1/32" {
		t.Fatalf("created = %+v", created)
	}
	var iface models.Interface
	if err := db.Where("device_id = ? AND name = ?", created.ID, "Loopback0").First(&iface).Error; err != nil {
		t.Fatal(err)
	}
	if iface.NetboxID == 0 {
		t.Fatal("interface was not stamped")
	}
	var addr models.Address
	if err := db.Where("interface_id = ?", iface.ID).First(&addr).Error; err != nil {
		t.Fatal(err)
	}
	if addr.NetboxID == 0 {
		t.Fatal("address was not stamped")
	}
	fake.mu.Lock()
	primary := fake.primary4
	deleted := fake.deleted
	fake.mu.Unlock()
	if primary == 0 || deleted != 0 {
		t.Fatalf("primary_ip4=%d deleted=%d", primary, deleted)
	}

	fake.mu.Lock()
	fake.failInterfaces = true
	fake.mu.Unlock()
	body.Name = "edge-2"
	c, rec = jsonRequest(t, http.MethodPost, "/api/device", body, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("fail status = %d body=%s", rec.Code, rec.Body.String())
	}
	var n int64
	if err := db.Model(&models.Device{}).Where("name = ?", "edge-2").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed NetBox create left a Factum device")
	}
	fake.mu.Lock()
	deleted = fake.deleted
	fake.mu.Unlock()
	if deleted == 0 {
		t.Fatal("NetBox device was not deleted after a later failure")
	}
}

func TestApiDeviceCreateVMInNetbox(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	fake := &deviceCreateNetboxFake{}
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = srv.URL
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	site := models.Site{Name: "STO", Source: models.SiteSourceNetbox, NetboxKind: models.SiteNetboxKindSite, NetboxID: 4}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.DeviceRole{Name: "Server", Slug: "server", Source: "netbox", NetboxID: 6}).Error; err != nil {
		t.Fatal(err)
	}
	ns, err := ipam.CreateNamespace(db, "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := ipam.Allocate(db, ns.ID, ns.VRFs[0].ID, "172.25.250.0/24", "loopback", ipam.PrefixDHCP{})
	if err != nil {
		t.Fatal(err)
	}
	vm := true
	vcpus := 4.0
	memory := 8192
	disk := 10240
	boot := "laststate"
	c, rec := jsonRequest(t, http.MethodPost, "/api/device", models.DeviceCreateDTO{
		Name: "vm-1", VM: &vm, SiteID: site.ID, Role: "Server", Status: "active", CreateInNetbox: true,
		VCPUs: &vcpus, Memory: &memory, Disk: &disk, StartOnBoot: &boot,
		Interfaces: []models.DeviceInterfaceInput{{
			Name: "eth0",
			Addresses: []models.DeviceAddressInput{{
				Address: "172.25.250.1/32", PrefixID: pfx.ID, Primary: true,
			}},
		}},
	}, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created models.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.VM || created.NetboxID == 0 || created.DeviceTypeID != 0 || created.PrimaryIPv4 != "172.25.250.1/32" {
		t.Fatalf("created = %+v", created)
	}
	fake.mu.Lock()
	body := fake.vmBody
	addrType := fake.addressType
	fake.mu.Unlock()
	if body["device_type"] != nil {
		t.Fatalf("vm payload included a device type: %#v", body)
	}
	if body["site"] != float64(4) || body["start_on_boot"] != "laststate" || body["vcpus"] != 4.0 || body["memory"] != float64(8192) || body["disk"] != float64(10240) {
		t.Fatalf("vm payload = %#v", body)
	}
	if addrType != "virtualization.vminterface" {
		t.Fatalf("address object type = %q", addrType)
	}
}

func TestApiDeviceCreateInNetboxReusesTemplateInterfaces(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	fake := &deviceCreateNetboxFake{seedOnCreate: []string{"Loopback0"}}
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = srv.URL
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	mfr := models.Manufacturer{Name: "Cisco", Slug: "cisco", NetboxID: 3}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "ASR", Slug: "asr", NetboxID: 9}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Loopback0", Type: "virtual"}).Error; err != nil {
		t.Fatal(err)
	}
	site := models.Site{Name: "STO", Source: models.SiteSourceNetbox, NetboxKind: models.SiteNetboxKindSite, NetboxID: 4}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	ns, err := ipam.CreateNamespace(db, "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := ipam.Allocate(db, ns.ID, ns.VRFs[0].ID, "172.25.250.0/24", "loopback", ipam.PrefixDHCP{})
	if err != nil {
		t.Fatal(err)
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/device", models.DeviceCreateDTO{
		Name: "edge-1", DeviceTypeID: dt.ID, SiteID: site.ID, Status: "active", CreateInNetbox: true,
		Interfaces: []models.DeviceInterfaceInput{{
			Name: "Loopback0",
			Addresses: []models.DeviceAddressInput{{
				Address: "172.25.250.1/32", PrefixID: pfx.ID, Primary: true,
			}},
		}},
	}, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var iface models.Interface
	if err := db.Where("name = ?", "Loopback0").First(&iface).Error; err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	posts := fake.interfacePosts
	var seeded uint
	for _, row := range fake.ifaces {
		if row.name == "Loopback0" {
			seeded = row.id
		}
	}
	fake.mu.Unlock()
	if posts != 0 {
		t.Fatalf("interface posts = %d, want 0", posts)
	}
	if iface.NetboxID == 0 || iface.NetboxID != seeded {
		t.Fatalf("interface netbox id = %d, seeded %d", iface.NetboxID, seeded)
	}
}

func TestApiDeviceUpdatePushesCustomFields(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	fake := &deviceUpdateNetboxFake{}
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = srv.URL
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	mfr := models.Manufacturer{Name: "Cisco", Slug: "cisco", NetboxID: 3}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "ASR", Slug: "asr", NetboxID: 9, Source: "netbox"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	site := models.Site{Name: "STO", Source: models.SiteSourceNetbox, NetboxKind: models.SiteNetboxKindSite, NetboxID: 4}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{
		Name: "lu1-lab10", NetboxID: 11, CfSource: "netbox", CfSourceID: 11,
		DeviceTypeID: dt.ID, SiteID: site.ID, Site: site.Name, Status: "active",
	}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}

	oxidized := true
	icinga := true
	librenms := false
	grafana := false
	alarms := true
	c, rec := jsonRequest(t, http.MethodPut, "/api/device/"+strconv.FormatUint(uint64(dev.ID), 10), models.DeviceCreateDTO{
		Name:              "lu1-lab10",
		DeviceTypeID:      dt.ID,
		SiteID:            site.ID,
		Status:            "active",
		CfLocation:        "row-a",
		CfMonitorIcinga:   &icinga,
		CfMonitorLibrenms: &librenms,
		CfMonitorGrafana:  &grafana,
		CfBackupOxidized:  &oxidized,
		CfAlarmInterfaces: &alarms,
	}, []string{"id"}, []string{strconv.FormatUint(uint64(dev.ID), 10)})
	if err := ctrl.ApiDeviceUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	cf, _ := fake.patch["custom_fields"].(map[string]any)
	fake.mu.Unlock()
	if cf["backup_oxidized"] != true {
		t.Fatalf("backup_oxidized = %#v, want true", cf["backup_oxidized"])
	}
	if cf["location"] != "row-a" || cf["monitor_icinga"] != true || cf["monitor_librenms"] != false ||
		cf["monitor_grafana"] != false || cf["alarm_interfaces"] != true {
		t.Fatalf("custom_fields = %#v", cf)
	}

	oxidized = false
	c, rec = jsonRequest(t, http.MethodPut, "/api/device/"+strconv.FormatUint(uint64(dev.ID), 10), models.DeviceCreateDTO{
		Name:             "lu1-lab10",
		DeviceTypeID:     dt.ID,
		SiteID:           site.ID,
		Status:           "active",
		CfBackupOxidized: &oxidized,
	}, []string{"id"}, []string{strconv.FormatUint(uint64(dev.ID), 10)})
	if err := ctrl.ApiDeviceUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d body=%s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	cf, _ = fake.patch["custom_fields"].(map[string]any)
	fake.mu.Unlock()
	if cf["backup_oxidized"] != false {
		t.Fatalf("cleared backup_oxidized = %#v, want false", cf["backup_oxidized"])
	}
}

type deviceUpdateNetboxFake struct {
	mu    sync.Mutex
	patch map[string]any
}

func (f *deviceUpdateNetboxFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/dcim/devices/") {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.patch = body
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 11})
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func TestApiDeviceCreateNetboxRequiresSite(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = "http://127.0.0.1:9"
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	mfr := models.Manufacturer{Name: "Cisco", Slug: "cisco"}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "ASR", Slug: "asr", NetboxID: 9}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/device", models.DeviceCreateDTO{
		Name: "edge-1", DeviceTypeID: dt.ID, CreateInNetbox: true,
	}, nil, nil)
	if err := ctrl.ApiDeviceCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var n int64
	if err := db.Model(&models.Device{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("rejected create left a device")
	}
}

type seededIface struct {
	device uint
	id     uint
	name   string
}

type deviceCreateNetboxFake struct {
	mu             sync.Mutex
	next           uint
	primary4       uint
	deleted        uint
	failInterfaces bool
	// seedOnCreate is the interface names NetBox would instantiate from the
	// device type. A later POST of the same name is a 400.
	seedOnCreate   []string
	ifaces         []seededIface
	interfacePosts int
	vmBody         map[string]any
	addressType    string
	vmDeleted      uint
}

func (f *deviceCreateNetboxFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/virtualization/virtual-machines/":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.vmBody = body
		f.next++
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next, "name": body["name"]})
	case r.Method == http.MethodPost && r.URL.Path == "/api/virtualization/interfaces/":
		f.interfacePosts++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		name, _ := body["name"].(string)
		f.next++
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next, "name": name})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/virtualization/virtual-machines/"):
		id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/virtualization/virtual-machines/"), "/")
		n, _ := strconv.ParseUint(id, 10, 64)
		f.vmDeleted = uint(n)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && r.URL.Path == "/api/dcim/devices/":
		f.next++
		devID := f.next
		for _, name := range f.seedOnCreate {
			f.next++
			f.ifaces = append(f.ifaces, seededIface{device: devID, id: f.next, name: name})
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": devID, "name": "edge"})
	case r.Method == http.MethodGet && r.URL.Path == "/api/dcim/interfaces/":
		dev := r.URL.Query().Get("device_id")
		results := []map[string]any{}
		for _, row := range f.ifaces {
			if strconv.FormatUint(uint64(row.device), 10) == dev {
				results = append(results, map[string]any{"id": row.id, "name": row.name})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	case r.Method == http.MethodPost && r.URL.Path == "/api/dcim/interfaces/":
		f.interfacePosts++
		if f.failInterfaces {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"detail":"no"}`)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		name, _ := body["name"].(string)
		dev, _ := body["device"].(float64)
		for _, row := range f.ifaces {
			if row.device == uint(dev) && row.name == name {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"__all__":["Interface with this Device and Name already exists."]}`)
				return
			}
		}
		f.next++
		f.ifaces = append(f.ifaces, seededIface{device: uint(dev), id: f.next, name: name})
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next, "name": name})
	case r.Method == http.MethodPost && r.URL.Path == "/api/ipam/ip-addresses/":
		f.next++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if typ, ok := body["assigned_object_type"].(string); ok {
			f.addressType = typ
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next, "address": body["address"]})
	case r.Method == http.MethodPatch && len(r.URL.Path) > len("/api/dcim/devices/"):
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if v, ok := body["primary_ip4"].(float64); ok {
			f.primary4 = uint(v)
		}
		_ = json.NewEncoder(w).Encode(body)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/dcim/devices/"):
		id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/dcim/devices/"), "/")
		n, _ := strconv.ParseUint(id, 10, 64)
		f.deleted = uint(n)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
