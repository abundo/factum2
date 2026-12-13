package active

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxPluginOutput = 64 * 1024

// PluginConfig is JSON for check_type=plugin.
type PluginConfig struct {
	Path string   `json:"path"` // absolute path to allowlisted binary
	Args []string `json:"args"` // argv only; never passed through a shell
}

// PluginRunner executes an allowlisted plugin. Injectable for tests.
type PluginRunner func(ctx context.Context, path string, args []string) (exitCode int, stdout, stderr string, err error)

// DefaultPluginRunner execs path with args (no shell), bounding combined output.
func DefaultPluginRunner(ctx context.Context, path string, args []string) (int, string, string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, limit: maxPluginOutput}
	cmd.Stderr = &limitedBuffer{buf: &stderr, limit: maxPluginOutput}
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if ok := errorAsExit(err, &ee); ok {
			code = ee.ExitCode()
			err = nil
		} else if ctx.Err() != nil {
			return 3, stdout.String(), stderr.String(), ctx.Err()
		} else {
			// Crash / not executable → UNKNOWN
			return 3, stdout.String(), stderr.String(), err
		}
	}
	return code, stdout.String(), stderr.String(), err
}

func errorAsExit(err error, target **exec.ExitError) bool {
	if err == nil {
		return false
	}
	ee, ok := err.(*exec.ExitError)
	if !ok {
		return false
	}
	*target = ee
	return true
}

type limitedBuffer struct {
	buf   *bytes.Buffer
	limit int
	hit   bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.hit {
		return len(p), nil
	}
	remain := l.limit - l.buf.Len()
	if remain <= 0 {
		l.hit = true
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = l.buf.Write(p[:remain])
		l.hit = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

// Allowlist holds absolute directory prefixes where plugins may live.
type Allowlist struct {
	Dirs []string
}

// ParseAllowlist splits a colon-separated directory list into cleaned abs paths.
func ParseAllowlist(s string) Allowlist {
	var dirs []string
	for _, p := range strings.Split(s, ":") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			continue
		}
		dirs = append(dirs, filepath.Clean(p))
	}
	return Allowlist{Dirs: dirs}
}

// Allowed reports whether path is an absolute file under an allowlisted dir.
func (a Allowlist) Allowed(path string) error {
	if path == "" {
		return fmt.Errorf("plugin path is empty")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("plugin path must be absolute")
	}
	clean := filepath.Clean(path)
	if clean != path && filepath.Clean(path) != clean {
		clean = filepath.Clean(path)
	}
	// Reject path tricks.
	if strings.Contains(path, "\x00") {
		return fmt.Errorf("plugin path invalid")
	}
	if len(a.Dirs) == 0 {
		return fmt.Errorf("plugin allowlist is empty")
	}
	for _, dir := range a.Dirs {
		rel, err := filepath.Rel(dir, clean)
		if err != nil {
			continue
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return nil
	}
	return fmt.Errorf("plugin path %q is outside allowlist", clean)
}

// RunPlugin executes a Nagios-compatible plugin under the allowlist.
// Timeout/crash → UNKNOWN (exit 3). Exit 0–3 map to OK/WARNING/CRITICAL/UNKNOWN.
func RunPlugin(ctx context.Context, raw json.RawMessage, allow Allowlist, run PluginRunner) Result {
	start := time.Now()
	var cfg PluginConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Result{State: StateUnknown, Message: "invalid plugin config: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	if err := allow.Allowed(cfg.Path); err != nil {
		return Result{State: StateUnknown, Message: err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	}
	// Resolve symlinks only for existence check; exec uses the configured path.
	if st, err := os.Stat(cfg.Path); err != nil {
		return Result{State: StateUnknown, Message: "plugin not found: " + err.Error(), ObservedAt: start.UTC(), ExitCode: 3}
	} else if st.IsDir() {
		return Result{State: StateUnknown, Message: "plugin path is a directory", ObservedAt: start.UTC(), ExitCode: 3}
	}
	for _, a := range cfg.Args {
		if strings.Contains(a, "\x00") {
			return Result{State: StateUnknown, Message: "plugin args invalid", ObservedAt: start.UTC(), ExitCode: 3}
		}
	}
	if run == nil {
		run = DefaultPluginRunner
	}

	code, stdout, stderr, err := run(ctx, cfg.Path, cfg.Args)
	dur := time.Since(start)
	now := time.Now().UTC()
	if err != nil {
		msg := err.Error()
		if ctx.Err() != nil {
			msg = "plugin timeout"
		} else if strings.TrimSpace(stderr) != "" {
			msg = truncate(strings.TrimSpace(stderr), 512)
		}
		return Result{
			State:      StateUnknown,
			Message:    msg,
			Duration:   dur,
			ObservedAt: now,
			ExitCode:   3,
		}
	}
	combined := stdout
	if strings.TrimSpace(stdout) == "" && strings.TrimSpace(stderr) != "" {
		combined = stderr
	}
	msg, perf := SplitPerfdata(combined)
	if msg == "" {
		msg = fmt.Sprintf("plugin exit %d", code)
	}
	state := StateFromExit(code)
	return Result{
		State:      state,
		Message:    msg,
		Duration:   dur,
		Perfdata:   perf,
		ObservedAt: now,
		ExitCode:   code,
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
