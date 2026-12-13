// factum2-monitor reconciles native monitoring targets and embeds a local
// collector for small sites (ADR-08). Feature flag default off.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/monitor"
	"github.com/abundo/factum2/internal/util"
)

type startCmd struct {
	cmdbase.Params `embed:""`
	Interval       time.Duration `default:"60s" help:"SNMP poll interval"`
	ReconcileEvery time.Duration `default:"5m" help:"Inventory reconcile interval"`
	CollectorID    string        `default:"local" help:"Collector perspective id for embedded polls"`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return monitor.Run(ctx, monitor.RunParams{
		DB:             db,
		CollectorID:    c.CollectorID,
		PollInterval:   c.Interval,
		ReconcileEvery: c.ReconcileEvery,
	})
}

type reconcileCmd struct {
	cmdbase.Params `embed:""`
}

func (c *reconcileCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	n, err := monitor.ReconcileTargets(context.Background(), db)
	if err != nil {
		return err
	}
	fmt.Printf("reconciled %d monitor targets\n", n)
	return nil
}

type CLI struct {
	Version     kong.VersionFlag      `short:"v" help:"Print version and quit"`
	ShowConfig  cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Migrate     cmdbase.MigrateCmd    `cmd:"" help:"Apply schema migrations"`
	Reconcile   reconcileCmd          `cmd:"" help:"Upsert monitor targets/checks from inventory once"`
	Start       startCmd              `cmd:"" help:"Reconcile and run embedded SNMP + active-check collector until stopped"`
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-monitor", "Native monitoring runtime (embedded collector for small sites)", buildinfo.Version)
}
