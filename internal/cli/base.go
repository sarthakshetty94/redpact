package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/wo658/redpact/internal/api"
)

// Bases reads and picks the base branch of the repository holding a folder
// and answers with what `redpact base` prints.
type Bases interface {
	Get(ctx context.Context, dir string) (api.BaseOutput, error)
	// Set picks branch, or leaves the base to Redpact when it is "".
	Set(ctx context.Context, dir, branch string) (api.BaseOutput, error)
}

// RuntimeBases asks the runtime, whose caches follow a changed base.
type RuntimeBases struct {
	Connect Connect
}

func (r RuntimeBases) Get(ctx context.Context, dir string) (api.BaseOutput, error) {
	client, err := r.Connect(ctx)
	if err != nil {
		return api.BaseOutput{}, err
	}
	return client.Base(ctx, dir)
}

func (r RuntimeBases) Set(ctx context.Context, dir, branch string) (api.BaseOutput, error) {
	client, err := r.Connect(ctx)
	if err != nil {
		return api.BaseOutput{}, err
	}
	return client.SetBase(ctx, dir, branch)
}

// baseCommand reads or picks the branch the repository's work merges into.
func baseCommand(ctx context.Context, args []string, env Env) int {
	if len(args) > 1 {
		return argumentError(env.Stderr, "redpact base", "unexpected argument", args[1])
	}
	if len(args) == 1 && args[0] != "--auto" && (args[0] == "" || strings.HasPrefix(args[0], "-")) {
		return argumentError(env.Stderr, "redpact base", "unknown flag", args[0], "--auto")
	}
	if env.Bases == nil {
		return baseAnswer(env, api.BaseOutput{}, errNoBases)
	}
	if len(args) == 0 {
		out, err := env.Bases.Get(ctx, env.Dir)
		return baseAnswer(env, out, err)
	}
	branch := args[0]
	if branch == "--auto" {
		branch = ""
	}
	out, err := env.Bases.Set(ctx, env.Dir, branch)
	return baseAnswer(env, out, err)
}

var errNoBases = errors.New("base branches need Redpact's data folder, which this machine does not have")

func baseAnswer(env Env, out api.BaseOutput, err error) int {
	if err != nil {
		out = api.BaseOutput{Error: &api.Problem{Code: "internal", Message: err.Error()}}
	}
	printJSON(env, out)
	if out.Error != nil {
		return exitFor(out.Error.Code)
	}
	return ExitPassed
}
