package main

// ---------------------------------------------------------------------------
//
// This program can be run on the primary server.
// Requires access to the BECS JSON-RPC API and the Netbox API.
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/becs"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.Params `embed:""`
}

type getElementCmd struct {
	Params `embed:""`
	Name   string `short:"n" required:""`
}

type syncCmd struct {
	Params `embed:""`
	Name   string `short:"n"`
	Job    bool   `short:"j" help:"${job}"`
	DryRun bool   `help:"Show the Netbox creates/updates/deletes BECS sync would apply, without writing to Netbox or factum"`
}

type CLI struct {
	Version    kong.VersionFlag      `short:"v" help:"Print version and quit"`
	GetElement getElementCmd         `cmd:"" name:"get-element" help:"Get one element from BECS"`
	ShowConfig cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Sync       syncCmd               `cmd:"" help:"Sync BECS elements into Netbox, then into factum"`
}

func (c *getElementCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		return err
	}
	client, err := becs.NewClientFromSettings(settings)
	if err != nil {
		return err
	}
	data, err := client.GetElement(c.Name, int(settings.BecsEapiOID))
	if err != nil {
		return err
	}
	if settings.DefaultDomain != "" {
		data.ShortName = util.ShortName(data.ShortName, settings.DefaultDomain)
		data.Name = util.FormatName(settings.DefaultDomain, data.ShortName)
	}
	util.Pprint(data)
	return nil
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	return becs.Sync(&c.Config, c.Name, reporter, c.DryRun)
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-becs", "Manage BECS", buildinfo.Version)
}
