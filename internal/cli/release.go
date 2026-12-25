package cli

import (
	"context"

	"github.com/wo658/redpact/internal/api"
)

// Releaser removes the workspace volume of the worktree holding a folder
// and answers with what `redpact release` prints.
type Releaser interface {
	Release(ctx context.Context, dir string) (api.ReleaseOutput, error)
}

// RuntimeReleaser asks the runtime to release: only it knows which runs
// are under way, so only it can tell a volume in use from one left behind.
type RuntimeReleaser struct {
	Connect Connect
}

func (r RuntimeReleaser) Release(ctx context.Context, dir string) (api.ReleaseOutput, error) {
	client, err := r.Connect(ctx)
	if err != nil {
		return api.ReleaseOutput{}, err
	}
	return client.Release(ctx, dir)
}

// release removes the worktree's workspace volume: the
// agent says it is done, so the disk is freed now rather than after 7 days.
func release(ctx context.Context, args []string, env Env) int {
	if len(args) > 0 {
		return argumentError(env.Stderr, "redpact release", "unexpected argument", args[0])
	}
	if env.Releaser == nil {
		printJSON(env, api.ReleaseOutput{Error: &api.Problem{Code: "internal", Message: "releasing needs Redpact's data folder, which this machine does not have"}})
		return ExitEnv
	}
	out, err := env.Releaser.Release(ctx, env.Dir)
	if err != nil {
		printJSON(env, api.ReleaseOutput{Error: &api.Problem{Code: "internal", Message: err.Error()}})
		return ExitEnv
	}
	printJSON(env, out)
	switch {
	case out.Error == nil:
		return ExitPassed
	case out.Error.Code == "no_worktree":
		return ExitInput
	default:
		return ExitEnv
	}
}
