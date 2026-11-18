package main

// ---------------------------------------------------------------------------
//
// This program can be run on librenms server
// Requires access to Factum API, librenms API and librenms mysql database
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/librenms"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type nameParams struct {
	Params `embed:""`
	Name   string `short:"n"`
	ID     int    `short:"i"`
}

type getDeviceCmd struct {
	nameParams `embed:""`
}

type getDevicePortsCmd struct {
	nameParams `embed:""`
}

type getLocationsCmd struct {
	nameParams `embed:""`
}

type getDevicesCmd struct {
	Params `embed:""`
}

type syncCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type normalizeCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type CLI struct {
	Version            kong.VersionFlag           `short:"v" help:"Print version and quit"`
	GetDevice          getDeviceCmd               `cmd:"" name:"get-device" help:"Get one librenms device"`
	GetDevicePorts     getDevicePortsCmd          `cmd:"" name:"get-device-ports" help:"Get all ports for one librenms device"`
	GetDevices         getDevicesCmd              `cmd:"" name:"get-devices" help:"Get all librenms devices"`
	GetLocations       getLocationsCmd            `cmd:"" name:"get-locations" help:"Get all librenms locations"`
	NormalizeHostnames normalizeCmd               `cmd:"" name:"normalize-hostnames" help:"Set display name and rename hostname to IP for devices not keyed on an IP"`
	ShowConfig         cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Sync               syncCmd                    `cmd:"" help:"Sync Librenms with Factum"`
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	l, err := librenms.NewFactumLibrenmsClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	err = l.Sync(reporter)
	return err
}

func (c *normalizeCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	l, err := librenms.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	renamed, err := l.NormalizeHostnames(reporter)
	if err != nil {
		return err
	}
	reporter.Emit(jobevent.Info, "normalize-hostnames: renamed %d device(s)", renamed)
	return nil
}

func (c *getDevicesCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	l, err := librenms.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	devices, err := l.DevicesGet()
	if err != nil {
		return err
	}
	util.Pprint(devices)
	return nil
}

func (c *getDeviceCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	l, err := librenms.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	var device *librenms.LibrenmsDevice
	if c.ID > 0 {
		device, err = l.DeviceGet(c.ID)
	} else {
		device, err = l.DeviceGetByName(c.Name)
	}
	if err != nil {
		return err
	}
	util.Pprint(device)
	return nil
}

func (c *getDevicePortsCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	fl, err := librenms.NewFactumLibrenmsClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	l := fl.Librenms
	var ports []*librenms.LibrenmsPort
	if c.ID > 0 {
		ports, err = l.PortsGet(c.ID)
	} else {
		var device *librenms.LibrenmsDevice
		device, err = l.DeviceGetByName(c.Name)
		if err != nil {
			return err
		}
		ports, err = l.PortsGet(device.DeviceID)
	}
	if err != nil {
		return err
	}
	util.Pprint(ports)
	return nil
}

func (c *getLocationsCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	l, err := librenms.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	locations, err := l.LocationsGet()
	if err != nil {
		return err
	}
	util.Pprint(locations)
	return nil
}

func main() {
	cli := &CLI{}
	cli.ShowConfig.Fetch = func(fc *util.ConfigFactum) (any, error) { return librenms.FetchRemoteConfig(fc) }
	cmdbase.Run(cli, os.Args[1:], "factum2-librenms", "Manage Librenms", buildinfo.Version)
}
