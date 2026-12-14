package active

import (
	"context"
	"encoding/json"
	"fmt"
)

// Deps holds injectable runners for tests.
type Deps struct {
	Ping   PingFn
	Dial   DialTCP
	HTTP   HTTPDo
	Lookup LookupFn
	Plugin PluginRunner
	Allow  Allowlist
}

// Run dispatches one active check by type.
func Run(ctx context.Context, checkType string, configJSON string, deps Deps) Result {
	raw := json.RawMessage(configJSON)
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	switch checkType {
	case TypeICMP:
		return RunICMP(ctx, raw, deps.Ping)
	case TypeTCP:
		return RunTCP(ctx, raw, deps.Dial)
	case TypeHTTP:
		return RunHTTP(ctx, raw, deps.HTTP)
	case TypeDNS:
		return RunDNS(ctx, raw, deps.Lookup)
	case TypePlugin:
		return RunPlugin(ctx, raw, deps.Allow, deps.Plugin)
	default:
		return Result{State: StateUnknown, Message: fmt.Sprintf("unsupported active check type %q", checkType), ExitCode: 3}
	}
}
