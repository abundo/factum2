package main

// ---------------------------------------------------------------------------
//
// This program can be run either on primary or a remote server. "start"
// listens for commands dispatched by the primary over the hub transport
// (internal/worker/hub_agent.go); "run" asks the primary to dispatch a
// command and streams the result back, talking to it over REST
// (factum.url/.token) rather than any direct worker-to-worker connection.
//
// ---------------------------------------------------------------------------

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/worker"
)

// Params embeds cmdbase.ParamsAgent, not cmdbase.Params - factum2-worker
// never reads the db/web/librenms sections of the full util.ConfigRoot
// (internal/worker only ever touches ConfigWorker), so
// there's no reason to force an operator to fill in unrelated required
// fields (web.jwtsecret etc.) just to run this binary.
type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type startCmd struct {
	Params `embed:""`
}

type runCmd struct {
	Params  `embed:""`
	Command string   `required:"" help:"Name of the predefined command to run"`
	Args    []string `arg:"" optional:"" name:"arg"`
}

type CLI struct {
	Version    kong.VersionFlag           `short:"v" help:"Print version and quit"`
	Run        runCmd                     `cmd:"" help:"Ask the primary to dispatch a predefined command to every agent configured for it and stream output back"`
	ShowConfig cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Start      startCmd                   `cmd:"" help:"Start the worker and run until stopped. worker.commands may be empty"`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	w := worker.New(&c.Config.Worker)
	w.SetStorageSocket(c.Config.Storage.Socket)
	return w.Start(ctx)
}

func (c *runCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	exitCode, err := worker.RunRemote(ctx, &c.Config.Factum, c.Command, c.Args, func(msg worker.LogMsg) {
		switch msg.Stream {
		case worker.StreamStdout:
			fmt.Println(msg.Data)
		case worker.StreamStderr:
			fmt.Fprintln(os.Stderr, msg.Data)
		}
	})
	if err != nil {
		return err
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
	return nil
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-worker", "Run factum background tasks dispatched by the primary over the hub transport", buildinfo.Version)
}
