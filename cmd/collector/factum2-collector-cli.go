// factum2-collector is the dedicated collector plane binary (ADR-08).
// For the lab slice it polls assignments from PostgreSQL (same embed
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
	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/internal/metrics/selfserve"
	"github.com/abundo/factum2/internal/metrics/vm"
	"github.com/abundo/factum2/internal/monitor"
	"github.com/abundo/factum2/internal/util"
)

type startCmd struct {
	cmdbase.Params `embed:""`
	Interval       time.Duration `default:"60s" help:"SNMP / active poll interval"`
	CollectorID    string        `default:"local" help:"Collector id matching monitor_assignments.collector_id"`
	Once           bool          `help:"Poll once and exit"`
	Listen         string        `help:"Optional self-metrics listen address (e.g. 127.0.0.1:9102) for /metrics /health /ready"`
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
	activeRunner := active.NewRunner(db, writer, active.RunnerOptions{
		CollectorID: c.CollectorID,
		PluginDirs:  settings.ActiveCheckPluginDirs,
		Version:     buildinfo.Version,
		Protocol:    monitor.ProtocolVersion,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if c.Listen != "" {
		reg := selfserve.New("collector", buildinfo.Version, c.CollectorID)
		reg.SetReady(func(reqCtx context.Context) error {
			return monitor.ReadyCheck(reqCtx, db, true)
		})
		reg.SetGauge("factum_monitor_series_budget", float64(budget))
		go func() {
			if err := reg.ListenAndServe(ctx, c.Listen); err != nil && ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "collector self-metrics: %v\n", err)
			}
		}()
	}

	runOnce := func() error {
		var first error
		// Heartbeat even when active checks are off so SNMP-only sites
		// still renew leases and show up under /api/monitoring/collectors.
		if err := activeRunner.Heartbeat(ctx); err != nil {
			first = err
		}
		if err := poller.RunOnce(ctx); err != nil && first == nil {
			first = err
		}
		if settings.ActiveChecksEnabled != nil && *settings.ActiveChecksEnabled {
			staleAfter := time.Duration(settings.ActiveCheckStaleAfterSeconds) * time.Second
			if staleAfter <= 0 {
				staleAfter = 180 * time.Second
			}
			if _, err := active.MarkStaleForLostCollectors(ctx, db, staleAfter, time.Now()); err != nil && first == nil {
				first = err
			}
			if err := activeRunner.RunOnce(ctx); err != nil && first == nil {
				first = err
			}
		}
		return first
	}

	if c.Once {
		return runOnce()
	}
	if err := runOnce(); err != nil {
		fmt.Fprintf(os.Stderr, "collector initial poll: %v\n", err)
	}
	t := time.NewTicker(c.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			// Refresh settings each tick for flag / plugin dirs.
			if s, err := util.GetOrCreateSettings(db); err == nil {
				settings = s
				activeRunner = active.NewRunner(db, writer, active.RunnerOptions{
					CollectorID: c.CollectorID,
					PluginDirs:  settings.ActiveCheckPluginDirs,
					Version:     buildinfo.Version,
					Protocol:    monitor.ProtocolVersion,
				})
			}
			if err := runOnce(); err != nil {
				fmt.Fprintf(os.Stderr, "collector poll: %v\n", err)
			}
		}
	}
}

type CLI struct {
	Version    kong.VersionFlag      `short:"v" help:"Print version and quit"`
	ShowConfig cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Start      startCmd              `cmd:"" help:"Poll assigned SNMP and active checks into VictoriaMetrics"`
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-collector", "Dedicated native metrics and active-check collector", buildinfo.Version)
}
