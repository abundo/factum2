package cmdbase

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/abundo/factum2/internal/util"
	"github.com/alecthomas/kong"
	"github.com/goccy/go-yaml"
)

// JobEventsHelp is the --job flag text shared by the sync CLIs.
const JobEventsHelp = "Emit structured job events (JSON lines) on stdout instead of human-readable output"

// CommonParams holds the logging flags shared by every command.
type CommonParams struct {
	Debug    bool   `short:"d" help:"Enable verbose debug logging"`
	Loglevel string `short:"l" enum:"error,warn,info,debug" default:"info" help:"Set log level"`
}

// ParamsAgent is the CLI config for binaries that only read factum/worker
// (default file /etc/factum2/factum2-worker.yaml). Config is filled from YAML
// in AfterApply. Those keys are not flags.
type ParamsAgent struct {
	CommonParams `embed:""`
	ConfigFile   string               `short:"f" default:"/etc/factum2/factum2-worker.yaml" help:"YAML config file"`
	Config       util.ConfigAgentRoot `kong:"-"`
}

// Params is the CLI config for binaries that read the full factum2.yaml
// (db, web, and the rest). Config is filled from YAML in AfterApply.
type Params struct {
	CommonParams `embed:""`
	ConfigFile   string          `short:"f" default:"/etc/factum2/factum2.yaml" help:"YAML config file"`
	Config       util.ConfigRoot `kong:"-"`
}

// AfterApply loads the YAML config file into Config. Kong calls it after
// flags are parsed and before the command runs. A missing file is an error.
func (p *ParamsAgent) AfterApply() error {
	return loadConfig(p.ConfigFile, &p.Config)
}

// AfterApply loads the YAML config file into Config.
func (p *Params) AfterApply() error {
	return loadConfig(p.ConfigFile, &p.Config)
}

func loadConfig(path string, dest any) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("config file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read config file %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("failed to unmarshal config file %s: %w", path, err)
	}
	return nil
}

// ShowConfigCmd prints the full factum2.yaml config.
type ShowConfigCmd struct {
	Params `embed:""`
}

// Run prints the loaded config.
func (c *ShowConfigCmd) Run() error {
	SetupLog(c.CommonParams)
	util.Pprint(c.Config)
	return nil
}

// MigrateCmd applies schema migrations and nothing else.
// Runtime commands connect with util.ConnectDatabase and must not call this
// as a side effect: migrating while factum2-web is serving will rewrite
// tables out from under the GUI. Stop the web process, run migrate, start
// it again. Uses Params (factum2.yaml with db:) even when the parent binary
// is otherwise a ParamsAgent API client.
type MigrateCmd struct {
	Params `embed:""`
}

// Run applies database migrations.
func (c *MigrateCmd) Run() error {
	SetupLog(c.CommonParams)
	db, err := util.ConnectDatabase(&c.Config.DB)
	if err != nil {
		return err
	}
	if err := util.MigrateDatabase(db); err != nil {
		return err
	}
	fmt.Println("database migrations applied")
	return nil
}

// ShowConfigAgentCmd prints a ParamsAgent config. Fetch, when set, loads
// database-backed settings from the primary over REST and prints them after
// the local config. A fetch failure is logged and the command still exits 0:
// show-config should report what it can when the primary is unreachable.
type ShowConfigAgentCmd struct {
	ParamsAgent `embed:""`
	Fetch       func(*util.ConfigFactum) (any, error) `kong:"-"`
}

// Run prints the local config and, when Fetch is set, the remote config.
func (c *ShowConfigAgentCmd) Run() error {
	SetupLog(c.CommonParams)
	util.Pprint(c.Config)
	if c.Fetch == nil {
		return nil
	}
	remote, err := c.Fetch(&c.Config.Factum)
	if err != nil {
		slog.Error("fetch remote config", "error", err)
		return nil
	}
	util.Pprint(remote)
	return nil
}

// HelpIfLeaf prints help and exits 0 when name is the selected command.
// Call it from a parent Run. Kong allows a command with Run to be invoked
// without a child, and it also calls that Run after the child Run. The name
// check keeps `factum2 sync` (no child) on the help-and-exit-0 path without
// reprinting help after `factum2 sync targets`.
func HelpIfLeaf(ctx *kong.Context, name string) error {
	sel := ctx.Selected()
	if sel == nil || sel.Name != name {
		return nil
	}
	if err := ctx.PrintUsage(false); err != nil {
		return err
	}
	ctx.Exit(0)
	return nil
}

func SetupLog(c CommonParams) error {
	level := c.Loglevel
	if c.Debug {
		level = "debug"
	}
	var logLevel slog.Level
	switch strings.ToLower(level) {
	case "debug":
		logLevel = slog.LevelDebug
	case "info":
		logLevel = slog.LevelInfo
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: logLevel == slog.LevelDebug,
	})
	slog.SetDefault(slog.New(handler))
	return nil
}

// osExit is os.Exit, swapped in tests so Run can be exercised without
// terminating the test process.
var osExit = os.Exit

// stop is panicked by Kong's exit hook so --help and --version can print
// and return instead of terminating the process.
type stop struct{ code int }

var (
	// Flags that take a value. -f before the subcommand is how the systemd
	// units invoke every binary; Kong only accepts a command's flags after
	// the command name, so these are moved onto the leaf before parse.
	globalValued = []string{"f", "config-file", "l", "loglevel"}
	globalBool   = []string{"d", "debug", "h", "help", "v", "version"}
)

// RelocateFlags moves valued and boolean flags (and an attached or following
// value) to the end of args, so they bind to the leaf command. A "--" ends
// the scan. Boolean flags do not consume the next argument.
func RelocateFlags(args, valued, boolean []string) []string {
	valuedSet := flagSet(valued)
	boolSet := flagSet(boolean)
	var kept, moved []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			kept = append(kept, args[i:]...)
			break
		}
		kind, inline := classifyFlag(a, valuedSet, boolSet)
		if kind == flagNone {
			kept = append(kept, a)
			continue
		}
		moved = append(moved, a)
		if kind == flagValued && !inline && i+1 < len(args) && args[i+1] != "--" && !strings.HasPrefix(args[i+1], "-") {
			i++
			moved = append(moved, args[i])
		}
	}
	return append(kept, moved...)
}

type flagKind int

const (
	flagNone flagKind = iota
	flagBool
	flagValued
)

func flagSet(names []string) map[string]struct{} {
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		m[n] = struct{}{}
	}
	return m
}

func classifyFlag(arg string, valued, boolean map[string]struct{}) (flagKind, bool) {
	if strings.HasPrefix(arg, "--") {
		body := arg[2:]
		name, _, inline := strings.Cut(body, "=")
		if _, ok := boolean[name]; ok {
			return flagBool, inline
		}
		if _, ok := valued[name]; ok {
			return flagValued, inline
		}
		return flagNone, false
	}
	if len(arg) < 2 || arg[0] != '-' {
		return flagNone, false
	}
	body := arg[1:]
	if _, ok := boolean[body]; ok {
		return flagBool, false
	}
	if _, ok := valued[body]; ok {
		return flagValued, false
	}
	// -ffile / -linfo: a one-letter flag with the value attached.
	short := body[:1]
	if _, ok := boolean[short]; ok && len(body) > 1 {
		return flagBool, true
	}
	if _, ok := valued[short]; ok && len(body) > 1 {
		return flagValued, true
	}
	return flagNone, false
}

// Execute parses args and runs the selected command. A bare invocation prints
// help and returns nil. --help and --version print and return nil.
func Execute(cli any, args []string, name, description, version string) (err error) {
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if s, ok := rec.(stop); ok {
			if s.code != 0 {
				err = fmt.Errorf("exit %d", s.code)
			}
			return
		}
		panic(rec)
	}()

	parser, err := kong.New(cli,
		kong.Name(name),
		kong.Description(description),
		kong.Vars{
			"version": name + " version " + version,
			"job":     JobEventsHelp,
		},
		kong.Exit(func(code int) { panic(stop{code}) }),
	)
	if err != nil {
		return err
	}
	args = RelocateFlags(args, globalValued, globalBool)
	// A bare invocation prints help, same as --help. It does not load config.
	if len(args) == 0 {
		args = []string{"--help"}
	}
	ctx, err := parser.Parse(args)
	if err != nil {
		return err
	}
	return ctx.Run()
}

// Run executes a command. Failures print "Error: ..." to stderr and exit 1.
// Usage is not printed on error. --help still works.
func Run(cli any, args []string, name, description, version string) {
	if err := Execute(cli, args, name, description, version); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		osExit(1)
	}
}
