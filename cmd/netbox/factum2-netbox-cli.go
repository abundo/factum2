package main

// ---------------------------------------------------------------------------
//
// This program can be run on primary server
// Requires access to Netbox API
//
// ---------------------------------------------------------------------------

import (
	"fmt"
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netbox"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.Params `embed:""`
}

type getDeviceCmd struct {
	Params `embed:""`
	Name   string `short:"n" help:"Name"`
	ID     int    `short:"i" help:"Device id"`
}

type getDevicesCmd struct {
	cmdbase.Params `embed:""`
}

type deviceTypeCmd struct {
	Params       `embed:""`
	Manufacturer string `short:"m" required:""`
	Model        string `required:""`
}

type syncCmd struct {
	Params `embed:""`
	Name   string `short:"n"`
	Job    bool   `short:"j" help:"${job}"`
	Delta  bool   `help:"Apply NetBox changes since the last sync instead of a full inventory"`
}

type syncDeltaCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type checkCmd struct {
	Params `embed:""`
	Update bool `short:"u" help:"Create or update webhooks, event rules and custom fields that are missing or drifted"`
}

type CLI struct {
	Version       kong.VersionFlag      `short:"v" help:"Print version and quit"`
	Check         checkCmd              `cmd:"" help:"Verify Netbox webhooks, event rules and custom fields; --update creates/updates them"`
	GetDevice     getDeviceCmd          `cmd:"" name:"get-device"`
	GetDeviceType deviceTypeCmd         `cmd:"" name:"get-device-type"`
	GetDevices    getDevicesCmd         `cmd:"" name:"get-devices"`
	ShowConfig    cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Sync          syncCmd               `cmd:"" help:"Sync Netbox with factum (full inventory, or --delta for changes since the last sync)"`
	SyncDelta     syncDeltaCmd          `cmd:"" name:"sync-delta" help:"Apply NetBox changes since the last sync (same as sync --delta)"`
}

// newNetbox connects to the database to read the Netbox API URL/token from
// the Settings table (admin-editable in the web UI) instead of the YAML
// config file, which no longer has a netbox: section.
func newNetbox(c *util.ConfigDB) (*netboxtool.NetboxClient, error) {
	db, err := util.ConnectDatabase(c)
	if err != nil {
		return nil, err
	}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		return nil, err
	}
	return netboxtool.NewNetboxClient(netboxtool.ConfigNetbox{
		URL:   settings.NetboxApiURL,
		Token: settings.NetboxApiToken,
	})
}

func runNetboxSync(p *cmdbase.Params, name string, job, delta bool) error {
	cmdbase.SetupLog(p.CommonParams)
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	if delta {
		if name != "" {
			return fmt.Errorf("--delta does not take a device name")
		}
		return netbox.SyncDelta(&p.Config, reporter)
	}
	return netbox.Sync(&p.Config, name, reporter)
}

func (c *getDeviceCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if c.Name == "" && c.ID == 0 {
		fmt.Println("Error:Specify name or id")
		return nil
	}
	nb, err := newNetbox(&c.Config.DB)
	if err != nil {
		return err
	}
	device, err := nb.GetDevice(c.Name, c.ID)
	if err != nil {
		return err
	}
	util.Pprint(device)
	return nil
}

func (c *getDevicesCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	nb, err := newNetbox(&c.Config.DB)
	if err != nil {
		return err
	}
	device, err := nb.GetDevices()
	if err != nil {
		return err
	}
	util.Pprint(device)
	return nil
}

func (c *deviceTypeCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	nb, err := newNetbox(&c.Config.DB)
	if err != nil {
		return err
	}
	deviceType, err := nb.GetDeviceType(c.Manufacturer, c.Model)
	if err != nil {
		return err
	}
	util.Pprint(deviceType)
	return nil
}

func (c *syncCmd) Run() error {
	return runNetboxSync(&c.Params.Params, c.Name, c.Job, c.Delta)
}

func (c *syncDeltaCmd) Run() error {
	return runNetboxSync(&c.Params.Params, "", c.Job, true)
}

func (c *checkCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	opts := netbox.CheckOptions{Update: c.Update}
	return netbox.Check(&c.Config, opts, jobevent.NewConsoleReporter(os.Stdout))
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-netbox", "Manage Netbox", buildinfo.Version)
}
