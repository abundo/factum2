package main

// ---------------------------------------------------------------------------
//
// This program can be run on oxidized server
// Requires access to Factum API, oxizided API, local oxidized config files
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/oxidized"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type deviceName struct {
	Params `embed:""`
	Name   string `short:"n" required:"" help:"Device name"`
}

type getDeviceCmd struct {
	deviceName `embed:""`
}

type getDeviceConfigCmd struct {
	deviceName `embed:""`
}

type getDevicesCmd struct {
	Params `embed:""`
}

type reloadCmd struct {
	Params `embed:""`
}

type syncCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type CLI struct {
	Version         kong.VersionFlag           `short:"v" help:"Print version and quit"`
	GetDevice       getDeviceCmd               `cmd:"" name:"get-device" help:"Get a single device from oxidized's router.db"`
	GetDeviceConfig getDeviceConfigCmd         `cmd:"" name:"get-device-config" help:"Fetch a device's last stored configuration from oxidized"`
	GetDevices      getDevicesCmd              `cmd:"" name:"get-devices" help:"Get all devices from oxidized's router.db"`
	Reload          reloadCmd                  `cmd:"" help:"Ask oxidized to reload its router.db"`
	ShowConfig      cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Sync            syncCmd                    `cmd:"" help:"Sync Oxidized with factum"`
}

func (c *getDeviceCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	ox, err := oxidized.RemoteClient(&c.Config)
	if err != nil {
		return err
	}
	device, err := ox.GetDevice(c.Name)
	if err != nil {
		return err
	}
	util.Pprint(device)
	return nil
}

func (c *getDeviceConfigCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	ox, err := oxidized.RemoteClient(&c.Config)
	if err != nil {
		return err
	}
	conf, err := ox.GetDeviceConfig(c.Name)
	if err != nil {
		return err
	}
	util.Pprint(conf)
	return nil
}

func (c *getDevicesCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	ox, err := oxidized.RemoteClient(&c.Config)
	if err != nil {
		return err
	}
	devices, err := ox.GetDevices()
	if err != nil {
		return err
	}
	util.Pprint(devices)
	return nil
}

func (c *reloadCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	ox, err := oxidized.RemoteClient(&c.Config)
	if err != nil {
		return err
	}
	_, err = ox.Reload()
	return err
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	factumOxidizedClient, err := oxidized.NewFactumOxidizedClient(&c.Config)
	if err != nil {
		return err
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	return factumOxidizedClient.Sync(reporter)
}

func main() {
	cli := &CLI{}
	cli.ShowConfig.Fetch = func(fc *util.ConfigFactum) (any, error) { return oxidized.FetchRemoteConfig(fc) }
	cmdbase.Run(cli, os.Args[1:], "factum2-oxidized", "Manage oxidized", buildinfo.Version)
}
