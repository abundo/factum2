package main

// ---------------------------------------------------------------------------
//
// CLI for drivers
//
// This program can be run either on primary or a remote server, e.g. one
// with network access to the devices - it needs no database access, only
// the Factum API (factum.url/factum.token), see drivers.NewDriverName
//
// ---------------------------------------------------------------------------

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/factum"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/util"
)

// Params embeds cmdbase.ParamsAgent, not cmdbase.Params - this binary only
// needs the factum section of the config (it reaches the device inventory
// over REST), so requiring a full ConfigRoot would force db/web/librenms
// values into the config file of every host running it.
type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type deviceName struct {
	Params   `embed:""`
	Name     string `short:"n" required:""`
	Username string `short:"u" required:"" env:"FACTUM_DRIVER_USERNAME"`
	Password string `short:"p" required:"" env:"FACTUM_DRIVER_PASSWORD"`
}

type execCmd struct {
	deviceName `embed:""`
	Cmd        string `required:""`
}

type versionCmd struct {
	deviceName `embed:""`
}

type runningConfigGetCmd struct {
	deviceName `embed:""`
	Json       bool `short:"j"`
}

type runningConfigSaveCmd struct {
	deviceName `embed:""`
}

type interfacesGetStatusCmd struct {
	deviceName `embed:""`
}

type setInterfaceDescriptionCmd struct {
	deviceName  `embed:""`
	Ifname      string `short:"i" required:"" help:"Interface name"`
	Description string `required:"" help:"Interface description"`
}

type getAllConfigCmd struct {
	deviceName `embed:""`
}

type opticalInventoryCmd struct {
	deviceName `embed:""`
}

type opticalInventoryApplyCmd struct {
	deviceName `embed:""`
}

type startCmd struct {
	Params `embed:""`
}

type CLI struct {
	Version                 kong.VersionFlag           `short:"v" help:"Print version and quit"`
	Exec                    execCmd                    `cmd:"" help:"Exec command on device"`
	GetAllConfig            getAllConfigCmd            `cmd:"" name:"get-all-config" help:"Get all device config, parsed"`
	InterfacesGetStatus     interfacesGetStatusCmd     `cmd:"" name:"interfaces-get-status" help:"Get interfaces status"`
	OpticalInventory        opticalInventoryCmd        `cmd:"" name:"optical-inventory" help:"Get Open ROADM optical inventory (ports, xconnects)"`
	OpticalInventoryApply   opticalInventoryApplyCmd   `cmd:"" name:"optical-inventory-apply" help:"Read Open ROADM inventory and persist it in Factum"`
	RunningConfigGet        runningConfigGetCmd        `cmd:"" name:"running-config-get" help:"Get device running-config"`
	RunningConfigSave       runningConfigSaveCmd       `cmd:"" name:"running-config-save" help:"Save running-config"`
	SetInterfaceDescription setInterfaceDescriptionCmd `cmd:"" name:"set-interface-description" help:"Set interface descriptions"`
	ShowConfig              cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Start                   startCmd                   `cmd:"" help:"Serve the SSH session pool (unix socket by default)"`
	VersionCmd              versionCmd                 `cmd:"" name:"version" help:"Show device version"`
}

func initDriverSSHPool(p *cmdbase.ParamsAgent) error {
	return drivers.InitSSHPoolFromDriver(p.Config.Driver)
}

// initDriverSSHPoolStart installs the in-process pool with client remote
// forced off so ServeMux handlers never HTTP to this process's own socket.
// Unix listen still uses SessionSocketPath(yaml.Socket).
func initDriverSSHPoolStart(p *cmdbase.ParamsAgent) error {
	d := p.Config.Driver
	d.Socket = "none"
	d.SessionURL = ""
	return drivers.InitSSHPoolFromDriver(d)
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPoolStart(&c.ParamsAgent); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer drivers.CloseSSHPool()
	return drivers.ServeSSHSession(ctx, c.Config.Driver)
}

func (c *execCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	data, err := dm.Exec(c.Cmd)
	if err != nil {
		return err
	}
	util.Pprint(data)
	return nil
}

func (c *versionCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	data, err := dm.Version()
	if err != nil {
		return err
	}
	util.Pprint(data)
	return nil
}

func (c *runningConfigGetCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	data, err := dm.RunningConfigGet(c.Json)
	if err != nil {
		return err
	}
	util.Pprint(data)
	return nil
}

func (c *runningConfigSaveCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	err = dm.RunningConfigSave()
	if err != nil {
		return err
	}
	return nil
}

func (c *interfacesGetStatusCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	data, err := dm.GetInterfacesStatus()
	if err != nil {
		return err
	}
	util.Pprint(data)
	return nil
}

func (c *setInterfaceDescriptionCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	intf := netboxtool.NBInterface{
		Name:        c.Ifname,
		Description: c.Description,
	}
	err = dm.SetInterfaceDescription(&intf)
	if err != nil {
		return err
	}
	util.Pprint(err)
	return nil
}

func (c *getAllConfigCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}

	dconf, err := dm.GetDeviceConfig()
	if err != nil {
		return err
	}
	util.Pprint(dconf)
	return nil
}

func (c *opticalInventoryCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	oc, ok := dm.(drivers.OpticalClient)
	if !ok {
		return errors.New("optical inventory is not supported on this platform")
	}
	inv, err := oc.GetOpticalInventory()
	if err != nil {
		return err
	}
	util.Pprint(inv)
	return nil
}

func (c *opticalInventoryApplyCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := initDriverSSHPool(&c.ParamsAgent); err != nil {
		return err
	}
	fc := factum.NewFactumClient(&c.Config.Factum)
	device, err := fc.GetDeviceByName(c.Name)
	if err != nil {
		return err
	}
	dm, err := drivers.NewDriverName(&c.Config.Factum, c.Name, c.Username, c.Password)
	if err != nil {
		return err
	}
	oc, ok := dm.(drivers.OpticalClient)
	if !ok {
		return errors.New("optical inventory is not supported on this platform")
	}
	inv, err := oc.GetOpticalInventory()
	if err != nil {
		return err
	}
	res, err := fc.ApplyOpticalInventory(device.ID, inv.ApplyInventory())
	if err != nil {
		return err
	}
	util.Pprint(res)
	return nil
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-driver", "driver", buildinfo.Version)
}
