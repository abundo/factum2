package main

// ---------------------------------------------------------------------------
//
// This program can be run on icinga server
// Requires access to Factum API, Icinga API and Icinga configuration files
//
// ---------------------------------------------------------------------------

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/icinga"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type syncCmd struct {
	Params `embed:""`
	Job    bool `short:"j" help:"${job}"`
}

type pollCmd struct {
	Params    `embed:""`
	Job       bool   `short:"j" help:"${job}"`
	Interval  string `short:"i" help:"Repeat until signal, waiting this long between cycles (for example 1m). Empty runs one cycle"`
	Workers   int    `short:"w" default:"32" help:"Devices polled at once"`
	StateFile string `short:"s" help:"Counter state file. Overrides worker.paths.icinga_interface_state"`
}

type hostsDownCmd struct {
	Params `embed:""`
}

type servicesDownCmd struct {
	Params `embed:""`
}

type showEventsCmd struct {
	Params `embed:""`
}

type CLI struct {
	Version         kong.VersionFlag           `short:"v" help:"Print version and quit"`
	GetHostsDown    hostsDownCmd               `cmd:"" name:"get-hosts-down" help:"Get all hosts in state down and not acknowledged"`
	GetServicesDown servicesDownCmd            `cmd:"" name:"get-services-down" help:"Get all services in state down and not acknowledged"`
	Poll            pollCmd                    `cmd:"" help:"Poll interface and ELINE status over SNMP and submit passive Icinga results"`
	ShowConfig      cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	ShowEvents      showEventsCmd              `cmd:"" name:"show-events" help:"Show events until CTRL-C pressed"`
	Sync            syncCmd                    `cmd:"" help:"Sync Icinga with factum"`
}

func (c *hostsDownCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client, err := icinga.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	res, err := client.GetHostsDown()
	if err != nil {
		return err
	}
	util.Pprint(res)
	return nil
}

func (c *servicesDownCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client, err := icinga.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	res, err := client.GetServicesDown()
	if err != nil {
		return err
	}
	util.Pprint(res)
	return nil
}

func (c *showEventsCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client, err := icinga.RemoteClient(&c.Config.Factum)
	if err != nil {
		return err
	}
	// def signal_handler(sig, frame):
	//     """Trap ctrl-c, do to proper termination"""
	//     global running
	//     running = False

	// signal.signal(signal.SIGINT, signal_handler)
	// print("Streaming events")
	// r = icinga.get_events()
	// for line in r.iter_lines(decode_unicode=True):
	//     if running:
	//         if line:
	//             data = json.loads(line)
	//             abutils.pprint(data)
	//     else:
	//         break
	util.Pprint(client)

	return nil
}

func (c *pollCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client, err := icinga.NewFactumIcingaClient(&c.Config)
	if err != nil {
		return err
	}
	var interval time.Duration
	if strings.TrimSpace(c.Interval) != "" {
		interval, err = time.ParseDuration(c.Interval)
		if err != nil {
			return fmt.Errorf("interval: %w", err)
		}
		if interval < 10*time.Second {
			return fmt.Errorf("interval %s is below 10s", interval)
		}
	}
	pipe, err := absoluteOptional(c.Config.Worker.Paths.IcingaCommandPipe, "worker.paths.icinga_command_pipe")
	if err != nil {
		return err
	}
	state := strings.TrimSpace(c.StateFile)
	if state == "" {
		state = c.Config.Worker.Paths.IcingaInterfaceState
	}
	state, err = absoluteOptional(state, "interface state file")
	if err != nil {
		return err
	}
	if state == "" && client.IcingaConfig.InterfacesFile != "" {
		state = filepath.Join(filepath.Dir(client.IcingaConfig.InterfacesFile), "interfaces.state")
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return client.Poll(ctx, icinga.PollOptions{
		Workers:     c.Workers,
		Interval:    interval,
		StateFile:   state,
		CommandPipe: pipe,
	}, reporter)
}

func (c *syncCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	factumIcingaClient, err := icinga.NewFactumIcingaClient(&c.Config)
	if err != nil {
		return err
	}
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	err = factumIcingaClient.Sync(reporter)
	if err != nil {
		return err
	}
	return nil
}

func absoluteOptional(path, name string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	return util.PinnedPath(path, "", name)
}

func main() {
	cli := &CLI{}
	cli.ShowConfig.Fetch = func(fc *util.ConfigFactum) (any, error) { return icinga.FetchRemoteConfig(fc) }
	cmdbase.Run(cli, os.Args[1:], "factum2-icinga", "Manage Icinga", buildinfo.Version)
}
