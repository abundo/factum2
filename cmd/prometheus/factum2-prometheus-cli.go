package main

// ---------------------------------------------------------------------------
//
// This program can be run on the prometheus / snmp_exporter server
// Requires access to Factum API; writes Prometheus file_sd for snmp_exporter
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/prometheus"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type syncCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type CLI struct {
	Version    kong.VersionFlag           `short:"v" help:"Print version and quit"`
	ShowConfig cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Sync       syncCmd                    `cmd:"" help:"Sync Prometheus snmp_exporter targets with factum"`
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client, err := prometheus.NewFactumPrometheusClient(&c.Config)
	if err != nil {
		return err
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	return client.Sync(reporter)
}

func main() {
	cli := &CLI{}
	cli.ShowConfig.Fetch = func(fc *util.ConfigFactum) (any, error) { return prometheus.FetchRemoteConfig(fc) }
	cmdbase.Run(cli, os.Args[1:], "factum2-prometheus", "Manage Prometheus snmp_exporter targets", buildinfo.Version)
}
