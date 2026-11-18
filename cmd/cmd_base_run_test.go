package cmdbase

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
)

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	fn()
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return buf.String()
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return buf.String()
}

type boomCmd struct{}

func (b *boomCmd) Run() error { return fmt.Errorf("kaboom") }

type boomCLI struct {
	Boom boomCmd `cmd:"" help:"fail on purpose"`
}

func TestRun_RuntimeErrorDoesNotPrintUsage(t *testing.T) {
	oldExit := osExit
	t.Cleanup(func() { osExit = oldExit })
	exitCode := 0
	osExit = func(code int) { exitCode = code }

	stderr := captureStderr(t, func() {
		Run(&boomCLI{}, []string{"boom"}, "testcli", "test", "dev")
	})

	if exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", exitCode)
	}
	if !strings.Contains(stderr, "Error: kaboom") {
		t.Fatalf("stderr = %q, want Error: kaboom", stderr)
	}
	if strings.Contains(stderr, "Usage:") || strings.Contains(stderr, "Commands:") {
		t.Fatalf("stderr dumped help on runtime error: %q", stderr)
	}
}

func TestRun_UserInputErrorDoesNotPrintUsage(t *testing.T) {
	oldExit := osExit
	t.Cleanup(func() { osExit = oldExit })
	exitCode := 0
	osExit = func(code int) { exitCode = code }

	stderr := captureStderr(t, func() {
		Run(&boomCLI{}, []string{"boom", "--no-such-flag"}, "testcli", "test", "dev")
	})

	if exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", exitCode)
	}
	if !strings.Contains(stderr, "Error:") {
		t.Fatalf("stderr = %q, want Error:", stderr)
	}
	if strings.Contains(stderr, "Usage:") || strings.Contains(stderr, "Commands:") {
		t.Fatalf("stderr dumped help on user input error: %q", stderr)
	}
}

func TestRun_HelpStillPrints(t *testing.T) {
	oldExit := osExit
	t.Cleanup(func() { osExit = oldExit })
	osExit = func(code int) {
		t.Fatalf("os.Exit(%d) called for --help", code)
	}

	stdout := captureStdout(t, func() {
		Run(&boomCLI{}, []string{"--help"}, "testcli", "test", "dev")
	})

	if !strings.Contains(stdout, "Commands:") || !strings.Contains(stdout, "boom") {
		t.Fatalf("stdout = %q, want help text", stdout)
	}
}

func TestRun_NoArgsPrintsHelp(t *testing.T) {
	oldExit := osExit
	t.Cleanup(func() { osExit = oldExit })
	osExit = func(code int) {
		t.Fatalf("os.Exit(%d) called for no args", code)
	}

	stdout := captureStdout(t, func() {
		Run(&boomCLI{}, nil, "testcli", "test", "dev")
	})

	if !strings.Contains(stdout, "Commands:") || !strings.Contains(stdout, "boom") {
		t.Fatalf("stdout = %q, want command help", stdout)
	}
}

func TestRun_Version(t *testing.T) {
	oldExit := osExit
	t.Cleanup(func() { osExit = oldExit })
	osExit = func(code int) {
		t.Fatalf("os.Exit(%d) called for --version", code)
	}

	cli := &struct {
		Version kong.VersionFlag `short:"v"`
		Boom    boomCmd          `cmd:""`
	}{}
	stdout := captureStdout(t, func() {
		Run(cli, []string{"--version"}, "testcli", "test", "1.2.3")
	})
	if strings.TrimSpace(stdout) != "testcli version 1.2.3" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestRelocateFlags(t *testing.T) {
	got := RelocateFlags(
		[]string{"-f", "/etc/factum2/factum2.yaml", "-d", "start", "-b", ":1"},
		globalValued, globalBool,
	)
	want := []string{"start", "-b", ":1", "-f", "/etc/factum2/factum2.yaml", "-d"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q want %q", got, want)
	}

	got = RelocateFlags(
		[]string{"--config-file=/tmp/x.yaml", "sync", "trigger", "-t", "dns"},
		globalValued, globalBool,
	)
	want = []string{"sync", "trigger", "-t", "dns", "--config-file=/tmp/x.yaml"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q want %q", got, want)
	}

	got = RelocateFlags([]string{"-linfo", "show-config"}, globalValued, globalBool)
	want = []string{"show-config", "-linfo"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q want %q", got, want)
	}

	got = RelocateFlags([]string{"-c", "Acme", "-c", "Beta", "-j", "sync"}, []string{"c", "company"}, []string{"j", "job"})
	want = []string{"sync", "-c", "Acme", "-c", "Beta", "-j"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("lime relocate got %q want %q", got, want)
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "factum2.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type agentCLI struct {
	ShowConfig ShowConfigAgentCmd `cmd:""`
}

func TestParamsAgentLoadYAML(t *testing.T) {
	path := writeConfig(t, `
factum:
  url: http://127.0.0.1:1
  token: secret
worker:
  listen: 127.0.0.1:9
`)
	cli := &agentCLI{}
	var execErr error
	captureStdout(t, func() {
		execErr = Execute(cli, []string{"-f", path, "show-config"}, "testcli", "test", "dev")
	})
	if execErr != nil {
		t.Fatal(execErr)
	}
	if cli.ShowConfig.Config.Factum.URL != "http://127.0.0.1:1" {
		t.Fatalf("url = %q", cli.ShowConfig.Config.Factum.URL)
	}
	if cli.ShowConfig.Config.Factum.Token != "secret" {
		t.Fatalf("token = %q", cli.ShowConfig.Config.Factum.Token)
	}
	if cli.ShowConfig.Config.Worker.Listen != "127.0.0.1:9" {
		t.Fatalf("listen = %q", cli.ShowConfig.Config.Worker.Listen)
	}
}

type fullCLI struct {
	ShowConfig ShowConfigCmd `cmd:""`
}

func TestParamsLoadYAML(t *testing.T) {
	path := writeConfig(t, `
db:
  host: 127.0.0.1
  database: factum2_test
web:
  bind: 127.0.0.1:1
  jwtsecret: test-secret
`)
	cli := &fullCLI{}
	var execErr error
	captureStdout(t, func() {
		execErr = Execute(cli, []string{"show-config", "-f", path}, "testcli", "test", "dev")
	})
	if execErr != nil {
		t.Fatal(execErr)
	}
	if cli.ShowConfig.Config.DB.Host != "127.0.0.1" || cli.ShowConfig.Config.DB.Database != "factum2_test" {
		t.Fatalf("db = %#v", cli.ShowConfig.Config.DB)
	}
	if cli.ShowConfig.Config.Web.JWTSecret != "test-secret" {
		t.Fatalf("jwt = %q", cli.ShowConfig.Config.Web.JWTSecret)
	}
}

func TestMissingConfigFile(t *testing.T) {
	err := Execute(&agentCLI{}, []string{"show-config", "-f", "/no/such.yaml"}, "testcli", "test", "dev")
	if err == nil || !strings.Contains(err.Error(), "failed to read config file /no/such.yaml") {
		t.Fatalf("err = %v", err)
	}
}

type helpLeaf struct {
	ParamsAgent `embed:""`
	ran         bool `kong:"-"`
}

func (l *helpLeaf) Run() error {
	l.ran = true
	return nil
}

type helpBranch struct {
	Leaf helpLeaf `cmd:"" help:"leaf command"`
}

func (b *helpBranch) Run(ctx *kong.Context) error {
	return HelpIfLeaf(ctx, "branch")
}

type helpApp struct {
	Branch helpBranch `cmd:"" help:"branch command"`
}

func TestHelpIfLeafBareBranch(t *testing.T) {
	app := &helpApp{}
	var execErr error
	stdout := captureStdout(t, func() {
		execErr = Execute(app, []string{"branch"}, "testcli", "test", "dev")
	})
	if execErr != nil {
		t.Fatal(execErr)
	}
	if app.Branch.Leaf.ran {
		t.Fatal("leaf ran for a bare branch")
	}
	if !strings.Contains(stdout, "leaf") {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestHelpIfLeafRunsChild(t *testing.T) {
	path := writeConfig(t, "factum:\n  url: http://127.0.0.1:1\n")
	app := &helpApp{}
	var execErr error
	captureStdout(t, func() {
		execErr = Execute(app, []string{"-f", path, "branch", "leaf"}, "testcli", "test", "dev")
	})
	if execErr != nil {
		t.Fatal(execErr)
	}
	if !app.Branch.Leaf.ran {
		t.Fatal("leaf did not run")
	}
	if app.Branch.Leaf.Config.Factum.URL != "http://127.0.0.1:1" {
		t.Fatalf("url = %q", app.Branch.Leaf.Config.Factum.URL)
	}
}
