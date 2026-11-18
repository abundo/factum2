package main

// ---------------------------------------------------------------------------
//
// This program can be run on primary server
// Requires access to Lime API
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/lime"
)

type Params struct {
	cmdbase.Params `embed:""`
}

type syncCmd struct {
	Params  `embed:""`
	Company []string `short:"c" sep:"none" help:"Company name to fetch (repeatable). If not specified, all companies are fetched"`
	Refresh bool     `short:"r" help:"Refresh data in cache from Lime"`
	Job     bool     `short:"j" help:"${job}"`
}

type CLI struct {
	Version    kong.VersionFlag      `short:"v" help:"Print version and quit"`
	ShowConfig cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Sync       syncCmd               `cmd:"" help:"Sync Lime into Factum and email a report when something changed"`
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	companies := c.Company
	if len(companies) == 0 {
		companies = []string{""}
	}
	l := lime.NewLime(&c.Config.DB)
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	err := l.SyncCustomers(companies, c.Refresh, reporter)
	return err
}

func main() {
	// -c/-r/-j used to sit on the cobra root, so units can pass them before
	// the subcommand. Move them onto sync, which is the only command that
	// reads them. -f/-d/-l are moved inside Run.
	args := cmdbase.RelocateFlags(os.Args[1:], []string{"c", "company"}, []string{"r", "refresh", "j", "job"})
	cmdbase.Run(&CLI{}, args, "factum2-lime", "lime", buildinfo.Version)
}
