package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	devicesync "github.com/abundo/factum2/internal/device-sync"
	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/factum"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/storage"
	"github.com/abundo/factum2/internal/util"
)

type Params struct {
	cmdbase.ParamsAgent `embed:""`
}

type pathCmd struct {
	Params `embed:""`
	Path   string `short:"p" required:"" help:"Repository path"`
}

type lsCmd struct {
	pathCmd `embed:""`
}

type mkdirCmd struct {
	pathCmd `embed:""`
}

type rmCmd struct {
	pathCmd `embed:""`
}

type moveCmd struct {
	Params `embed:""`
	From   string `required:"" help:"Source path"`
	To     string `short:"t" required:"" help:"Destination path"`
}

type copyCmd struct {
	Params      `embed:""`
	Name        string `short:"n" required:"" help:"Device name"`
	Path        string `short:"p" required:"" help:"Repository file path"`
	Protocol    string `required:"" enum:"http,tftp,scp,sftp"`
	Destination string `help:"On-device destination path (default: basename)"`
	Job         bool   `short:"j" help:"Emit structured job events on stdout"`
}

type startCmd struct {
	Params `embed:""`
}

type CLI struct {
	Version    kong.VersionFlag           `short:"v" help:"Print version and quit"`
	Copy       copyCmd                    `cmd:"" help:"Copy a repository file to a device (http/tftp pull, scp/sftp push)"`
	Ls         lsCmd                      `cmd:"" help:"List a repository directory"`
	Mkdir      mkdirCmd                   `cmd:"" help:"Create a repository directory"`
	Mv         moveCmd                    `cmd:"" help:"Move or rename a repository path"`
	Rm         rmCmd                      `cmd:"" help:"Delete a repository file or empty directory"`
	ShowConfig cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Start      startCmd                   `cmd:"" help:"Serve the repository (unix API plus device HTTP/TFTP/SFTP)"`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	cfg, err := storage.FetchRemoteConfig(&c.Config.Factum)
	if err != nil {
		return err
	}
	root, err := storage.ResolveRoot(c.Config.Worker.Paths, cfg)
	if err != nil {
		return err
	}
	repo, err := storage.NewRepo(root)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return (&storage.Server{
		Repo:   repo,
		Config: *cfg,
		Socket: storage.StorageSocketPath(c.Config.Storage.Socket),
	}).Run(ctx)
}

func (c *lsCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	repo, err := openRepo(&c.Params)
	if err != nil {
		return err
	}
	ents, err := repo.List(c.Path)
	if err != nil {
		return err
	}
	util.Pprint(ents)
	return nil
}

func (c *mkdirCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	repo, err := openRepo(&c.Params)
	if err != nil {
		return err
	}
	return repo.Mkdir(c.Path)
}

func (c *rmCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	repo, err := openRepo(&c.Params)
	if err != nil {
		return err
	}
	return repo.Remove(c.Path)
}

func (c *moveCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	repo, err := openRepo(&c.Params)
	if err != nil {
		return err
	}
	return repo.Move(c.From, c.To)
}

func (c *copyCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	if err := drivers.InitSSHPoolFromDriver(c.Config.Driver); err != nil {
		return err
	}
	defer drivers.CloseSSHPool()
	var reporter jobevent.Reporter = jobevent.NewConsoleReporter(os.Stdout)
	if c.Job {
		reporter = jobevent.NewStdoutReporter(os.Stdout)
	}
	return runCopy(&c.Params, reporter, c.Name, c.Path, c.Protocol, c.Destination)
}

func main() {
	cli := &CLI{}
	cli.ShowConfig.Fetch = func(fc *util.ConfigFactum) (any, error) { return storage.FetchRemoteConfig(fc) }
	cmdbase.Run(cli, os.Args[1:], "factum2-storage", "Software image repository and copy-to-device", buildinfo.Version)
}

func openRepo(p *Params) (*storage.Repo, error) {
	cfg, err := storage.FetchRemoteConfig(&p.Config.Factum)
	if err != nil {
		return nil, err
	}
	root, err := storage.ResolveRoot(p.Config.Worker.Paths, cfg)
	if err != nil {
		return nil, err
	}
	return storage.NewRepo(root)
}

func runCopy(p *Params, reporter jobevent.Reporter, name, rel, protocol, dest string) error {
	protocol, err := storage.NormalizeProtocol(protocol)
	if err != nil {
		return err
	}
	cfg, err := storage.FetchRemoteConfig(&p.Config.Factum)
	if err != nil {
		return err
	}
	root, err := storage.ResolveRoot(p.Config.Worker.Paths, cfg)
	if err != nil {
		return err
	}
	repo, err := storage.NewRepo(root)
	if err != nil {
		return err
	}
	if _, err := repo.Stat(rel); err != nil {
		return err
	}
	ds, err := devicesync.FetchRemoteConfig(&p.Config.Factum)
	if err != nil {
		return err
	}
	user, pass, err := lookupAuth(ds.Auth, name)
	if err != nil {
		return err
	}
	device, err := factum.NewFactumClient(&p.Config.Factum).GetDeviceByName(name)
	if err != nil {
		return err
	}
	host := drivers.DeviceFQDN(device.Name, cfg.DefaultDomain)
	req := storage.CopyRequest{
		Path:        rel,
		Device:      name,
		Protocol:    protocol,
		Destination: dest,
		Username:    user,
		Password:    pass,
		Platform:    device.Platform,
		Host:        host,
	}
	reporter.Emit(jobevent.Info, "copy %s → %s (%s)", rel, name, protocol)
	switch protocol {
	case "http", "tftp":
		src, err := storage.SourceURL(cfg, protocol, rel)
		if err != nil {
			return err
		}
		reporter.Emit(jobevent.Info, "device pull %s", src)
		out, err := storage.PullToDevice(req, src)
		if strings.TrimSpace(out) != "" {
			reporter.Emit(jobevent.Info, "%s", out)
		}
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
	case "scp", "sftp":
		reporter.Emit(jobevent.Info, "push from storage host")
		if err := storage.PushToDevice(repo, req); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}
	reporter.Emit(jobevent.Info, "copy finished")
	return nil
}

func lookupAuth(auth map[string]util.ConfigDeviceSyncAuth, name string) (string, string, error) {
	if a, ok := auth[name]; ok && a.Username != "" && a.Password != "" {
		return a.Username, a.Password, nil
	}
	if a, ok := auth["default"]; ok && a.Username != "" && a.Password != "" {
		return a.Username, a.Password, nil
	}
	return "", "", fmt.Errorf("no device-sync credentials for %q (and no default)", name)
}
