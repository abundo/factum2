package main

// ---------------------------------------------------------------------------
//
// This program runs on the primary (same host as factum2-web). It needs no
// direct database access, only the Factum REST API (factum.url / factum.token).
// It does not use the worker hub unix socket — even when factum2-worker is
// co-located — see util.WithoutHubSocket.
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	devicesync "github.com/abundo/factum2/internal/device-sync"
	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/factum"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netbox"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type syncCmd struct {
	Params     `embed:""`
	Job        bool   `short:"j" help:"${job}"`
	Name       string `short:"n" help:"Sync only the device with this name"`
	Platform   string `short:"p" help:"Sync only devices with this Netbox platform"`
	Unattended bool   `short:"u" help:"Don't prompt before deleting an interface or address"`
}

type CLI struct {
	Version    kong.VersionFlag           `short:"v" help:"Print version and quit"`
	ShowConfig cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Sync       syncCmd                    `cmd:"" help:"Sync devices with Netbox"`
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := drivers.InitSSHPoolFromDriver(c.Config.Driver); err != nil {
		return err
	}

	// REST to factum2-web, not the co-located worker socket.
	factumCfg := util.WithoutHubSocket(c.Config.Factum)

	factumClient := factum.NewFactumClient(&factumCfg)
	cfg, err := devicesync.FetchRemoteConfig(&factumCfg)
	if err != nil {
		return err
	}
	// NetBox stays optional. A disabled integration still writes Factum.
	var nb devicesync.NetboxAPI
	if cfg.NetboxEnabled {
		client, err := netbox.RemoteClient(&factumCfg)
		if err != nil {
			return err
		}
		nb = client
	}

	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}

	return devicesync.Sync(nb, factumClient, cfg, reporter, devicesync.SyncOptions{
		Name:     c.Name,
		Platform: c.Platform,
		// A --job run's stdout is JSON lines, not a place
		// to put an interactive y/n prompt.
		Unattended: c.Unattended || c.Job,
		Inventory:  devicesync.NewFactumInventory(factumClient),
	})
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-device-sync", "Sync device interfaces/addresses/connections with Netbox", buildinfo.Version)
}
