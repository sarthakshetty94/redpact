package setup

import (
	"context"
	"errors"
	"io/fs"

	"github.com/wo658/redpact/internal/runner"
)

// ProjectFiles reads files.
type ProjectFiles interface {
	ReadFile(path string) ([]byte, error)
}

// Skill finds the entry skill.
type Skill interface {
	Status(ctx context.Context, req ConnectorRequest) (ConnectorStatus, error)
}

// ProjectService connects projects. Every field is required.
type ProjectService struct {
	Worktree Worktree
	Files    ProjectFiles
	Skill    Skill
}

// Request asks to connect the repository that contains Dir.
type Request struct {
	Dir string
}

// Result is what Connect did and whether the repository has settings yet.
type Result struct {
	Root          string
	SettingsPath  string
	SettingsFound bool
	// Skill is whether the repository holds the entry skill for Claude Code.
	Skill ConnectorStatus
}

// ProjectCode identifies why a request could not be done.
type ProjectCode string

// ProjectNoWorktree means the folder is not inside a git worktree.
const ProjectNoWorktree ProjectCode = "no_worktree"

// ProjectError is a request that could not be done.
type ProjectError struct {
	Code ProjectCode
	Err  error
}

func (e *ProjectError) Error() string { return string(e.Code) + ": " + e.Err.Error() }

func (e *ProjectError) Unwrap() error { return e.Err }

// Connect finds the repository that contains req.Dir and reports whether it
// already has settings and the entry skill. It writes nothing.
func (s ProjectService) Connect(ctx context.Context, req Request) (Result, error) {
	root, err := s.Worktree.Root(ctx, req.Dir)
	if err != nil {
		return Result{}, &ProjectError{Code: ProjectNoWorktree, Err: err}
	}
	res := Result{Root: root}
	_, res.SettingsPath, err = runner.ReadSettings(s.Files, root, func() (string, error) { return s.Worktree.Repo(ctx, root) })
	switch {
	case err == nil:
		res.SettingsFound = true
	case !errors.Is(err, fs.ErrNotExist):
		return Result{}, err
	}
	res.Skill, err = s.Skill.Status(ctx, ConnectorRequest{
		Target: TargetClaude,
		Scope:  ScopeRepo,
		Dir:    root,
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}
