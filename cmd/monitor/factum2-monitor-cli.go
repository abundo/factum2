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
	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/internal/metrics/selfserve"
	"github.com/abundo/factum2/internal/monitor"
	"github.com/abundo/factum2/internal/util"
)

type startCmd struct {
	cmdbase.Params `embed:""`
	Interval       time.Duration `default:"60s" help:"SNMP poll interval"`
	ReconcileEvery time.Duration `default:"5m" help:"Inventory reconcile interval"`
	CollectorID    string        `default:"local" help:"Collector perspective id for embedded polls"`
	Listen         string        `help:"Optional self-metrics listen address (e.g. 127.0.0.1:9101) for /metrics /health /ready"`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if c.Listen != "" {
		reg := selfserve.New("monitor", buildinfo.Version, c.CollectorID)
		reg.SetSnapshot(func(reqCtx context.Context) []selfserve.Sample {
			return monitor.SnapshotDB(reqCtx, db)
		})
		reg.SetReady(func(reqCtx context.Context) error {
			// Liveness stays up while flag off; readiness requires native path.
			return monitor.ReadyCheck(reqCtx, db, true)
		})
		go func() {
			if err := reg.ListenAndServe(ctx, c.Listen); err != nil && ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "monitor self-metrics: %v\n", err)
			}
		}()
	}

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

type drainCmd struct {
	cmdbase.Params `embed:""`
	CollectorID    string `name:"collector-id" required:"" help:"Collector to drain (clear leases, bump epochs)"`
}

func (c *drainCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	n, err := monitor.DrainCollector(context.Background(), db, c.CollectorID, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Printf("drained %d assignments for collector %q\n", n, c.CollectorID)
	return nil
}

type reassignCmd struct {
	cmdbase.Params `embed:""`
	From           string `required:"" help:"Source collector id"`
	To             string `required:"" help:"Destination collector id"`
}

func (c *reassignCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	moved, skipped, err := monitor.ReassignAssignments(context.Background(), db, c.From, c.To, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Printf("reassigned moved=%d skipped=%d from %q to %q\n", moved, skipped, c.From, c.To)
	return nil
}

type heartbeatCmd struct {
	cmdbase.Params `embed:""`
	CollectorID    string `default:"local" name:"collector-id" help:"Collector id to heartbeat once"`
}

func (c *heartbeatCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	r := active.NewRunner(db, nil, active.RunnerOptions{
		CollectorID: c.CollectorID,
		Version:     buildinfo.Version,
		Protocol:    monitor.ProtocolVersion,
	})
	if err := r.Heartbeat(context.Background()); err != nil {
		return err
	}
	fmt.Printf("heartbeat ok collector=%q protocol=%d version=%s\n", c.CollectorID, monitor.ProtocolVersion, buildinfo.Version)
	return nil
}

type CLI struct {
	Version     kong.VersionFlag      `short:"v" help:"Print version and quit"`
	ShowConfig  cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Migrate     cmdbase.MigrateCmd    `cmd:"" help:"Apply schema migrations"`
	Reconcile   reconcileCmd          `cmd:"" help:"Upsert monitor targets/checks from inventory once"`
	Start       startCmd              `cmd:"" help:"Reconcile and run embedded SNMP + active-check collector until stopped"`
	Drain       drainCmd              `cmd:"" help:"Clear leases for a collector before stop/upgrade (M7)"`
	Reassign    reassignCmd           `cmd:"" help:"Move assignments from one collector to another (M7)"`
	Heartbeat   heartbeatCmd          `cmd:"" help:"Upsert collector last_seen once (ops / smoke)"`
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-monitor", "Native monitoring runtime (embedded collector for small sites)", buildinfo.Version)
}
