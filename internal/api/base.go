package api

import (
	"context"
	"net/http"
	"net/url"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/runner"
	"github.com/wo658/redpact/internal/setup"
)

// BaseOutput is the answer to reading or picking a repository's base
// branch. The runtime sends it and `redpact base` prints it as it is.
type BaseOutput struct {
	OK bool `json:"ok"`
	*checkout.BaseChoice
	Error *Problem `json:"error,omitempty"`
}

func (o BaseOutput) answered() bool { return o.OK || o.Error != nil }

// baseRequest picks a base branch.
type baseRequest struct {
	Branch string `json:"branch"`
}

// BaseCodes are the error codes a base branch request answers with.
var BaseCodes = []string{string(setup.NoWorktree), string(runner.GitMissing), "invalid_request", "not_found", "internal"}

// Base reads the base branch of the repository holding dir. A refusal is
// an answer, not an error: its Error says why; so for SetBase.
func (c Client) Base(ctx context.Context, dir string) (BaseOutput, error) {
	return c.baseCall(ctx, dir, http.MethodGet, nil)
}

// SetBase picks branch as the base of the repository holding dir, or, when
// branch is "", leaves the base to Redpact again.
func (c Client) SetBase(ctx context.Context, dir, branch string) (BaseOutput, error) {
	if branch == "" {
		return c.baseCall(ctx, dir, http.MethodDelete, nil)
	}
	return c.baseCall(ctx, dir, http.MethodPost, baseRequest{Branch: branch})
}

func (c Client) baseCall(ctx context.Context, dir, method string, body any) (BaseOutput, error) {
	co, refused, err := c.checkoutOf(ctx, dir)
	if err != nil || refused != nil {
		return BaseOutput{Error: refused}, err
	}
	return ask[BaseOutput](ctx, c, method, "/api/v1/repos/"+url.PathEscape(co.RepoID)+"/base", body)
}
