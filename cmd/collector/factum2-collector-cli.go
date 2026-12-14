// factum2-collector is the dedicated collector plane binary (ADR-08).
// For the M3 lab slice it polls assignments from PostgreSQL (same embed
// path as factum2-monitor). Remote ConfigSnapshot/ObservationBatch transport
// is later; do not overload the worker hub command frame.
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
	"github.com/abundo/factum2/internal/collector"
	"github.com/abundo/factum2/internal/metrics/vm"
	"github.com/abundo/factum2/internal/util"
)

type startCmd struct {
	cmdbase.Params `embed:""`
	Interval       time.Duration `default:"60s" help:"SNMP poll interval"`
	CollectorID    string        `default:"local" help:"Collector id matching monitor_assignments.collector_id"`
	Once           bool          `help:"Poll once and exit"`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		return err
	}
	if settings.NativeMonitorEnabled == nil || !*settings.NativeMonitorEnabled {
		return fmt.Errorf("native monitor is disabled (Settings.native_monitor_enabled); refusing to poll")
	}
	if settings.VictoriaMetricsURL == "" {
		return fmt.Errorf("Settings.victoria_metrics_url is empty")
	}
	budget := settings.NativeMonitorSeriesBudget
	if budget <= 0 {
		budget = 500
	}
	writer := vm.New(settings.VictoriaMetricsURL)
	poller := collector.NewPoller(db, writer, collector.Options{
		CollectorID:  c.CollectorID,
		SeriesBudget: budget,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if c.Once {
		return poller.RunOnce(ctx)
	}
	return poller.Loop(ctx, c.Interval)
}

type CLI struct {
	Version    kong.VersionFlag      `short:"v" help:"Print version and quit"`
	ShowConfig cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Start      startCmd              `cmd:"" help:"Poll assigned SNMP IF-MIB checks into VictoriaMetrics"`
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-collector", "Dedicated native metrics collector (IF-MIB vertical slice)", buildinfo.Version)
}
