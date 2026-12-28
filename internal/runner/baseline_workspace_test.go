package runner

import (
	"context"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
)

// The same case failing in two environments may fail for two reasons, so a
// failure is only compared when both sides run in a container or both on the
// host. Settings that cannot be read are neither.
func TestTestComparesOnlyLikeEnvironments(t *testing.T) {
	const tested = `"tests": {"unit": {"mode": "in-process", "command": "unit-cmd", "results": {"format": "go-json"}}}`
	const (
		onHost      = `{` + tested + `}`
		inContainer = `{` + tested + `, "workspace": {"image": "worktree-image"}}`
		baseInOwn   = `{` + tested + `, "workspace": {"image": "base-image"}}`
	)
	ready := evidence.Verdict{State: evidence.StateReady, Reasons: []evidence.Reason{}}
	unknown := evidence.Verdict{State: evidence.StateUnverified, Reasons: []evidence.Reason{evidence.ReasonNotCompared}}
	basePath := "/home/state/base/" + evidence.RepoID("/main")
	tests := []struct {
		name     string
		worktree string
		// base is the base branch's settings file; empty means it has none.
		base string
		// local is the settings file in the main worktree, kept out of Git.
		local       string
		wantState   evidence.TestState
		wantVerdict evidence.Verdict
		wantImages  []string
		wantHost    []string
		wantWarning string
	}{
		{
			name: "container, base settings missing", worktree: inContainer,
			wantState: evidence.TestStateNotCompared, wantVerdict: unknown, wantImages: []string{"worktree-image"},
			wantWarning: "cannot compare failures with main: the tests ran in a container here, but main has no workspace",
		},
		{
			name: "container, base settings unparsable", worktree: inContainer, base: `{`,
			wantState: evidence.TestStateNotCompared, wantVerdict: unknown, wantImages: []string{"worktree-image"},
			wantWarning: "cannot compare failures with main: cannot read the settings on main: ",
		},
		{
			name: "container, base settings without a workspace", worktree: inContainer, base: onHost,
			wantState: evidence.TestStateNotCompared, wantVerdict: unknown, wantImages: []string{"worktree-image"},
			wantWarning: "cannot compare failures with main: the tests ran in a container here, but main has no workspace",
		},
		{
			name: "container, base settings kept out of Git", worktree: inContainer, local: baseInOwn,
			wantState: evidence.TestStateBrokenOnBase, wantVerdict: ready, wantImages: []string{"worktree-image", "base-image"},
			wantWarning: "unit fails on main too",
		},
		{
			name: "container, the commit's settings before local ones", worktree: inContainer, base: baseInOwn, local: onHost,
			wantState: evidence.TestStateBrokenOnBase, wantVerdict: ready, wantImages: []string{"worktree-image", "base-image"},
			wantWarning: "unit fails on main too",
		},
		{
			name: "container on both sides, each its own", worktree: inContainer, base: baseInOwn,
			wantState: evidence.TestStateBrokenOnBase, wantVerdict: ready, wantImages: []string{"worktree-image", "base-image"},
			wantWarning: "unit fails on main too",
		},
		{
			name: "host, base settings missing", worktree: onHost,
			wantState: evidence.TestStateBrokenOnBase, wantVerdict: ready, wantHost: []string{recordRoot, basePath},
			wantWarning: "unit fails on main too",
		},
		{
			name: "host, base settings unparsable", worktree: onHost, base: `{`,
			wantState: evidence.TestStateNotCompared, wantVerdict: unknown, wantHost: []string{recordRoot},
			wantWarning: "cannot compare failures with main: cannot read the settings on main: ",
		},
		{
			name: "host on both sides", worktree: onHost, base: onHost,
			wantState: evidence.TestStateBrokenOnBase, wantVerdict: ready, wantHost: []string{recordRoot, basePath},
			wantWarning: "unit fails on main too",
		},
		{
			name: "host, base in a container", worktree: onHost, base: baseInOwn,
			wantState: evidence.TestStateNotCompared, wantVerdict: unknown, wantHost: []string{recordRoot},
			wantWarning: "cannot compare failures with main: the tests ran on the host here, but main runs them in a container",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.files.write(recordRoot+"/"+config.SettingsFile, []byte(tt.worktree))
			if tt.base != "" {
				h.files.write(basePath+"/"+config.SettingsFile, []byte(tt.base))
			}
			if tt.local != "" {
				h.files.write("/main/"+config.SettingsFile, []byte(tt.local))
			}
			h.worktree.states = []sourceState{{commit: "c1", tree: "t1"}, {commit: "c1", tree: "t1"}}
			containers := &fakeContainers{session: &fakeSession{exit: 1}}
			h.service.Runner.Containers = containers
			h.service.Runner.Results = &fakeResults{cases: []evidence.Case{{Suite: "S", Name: "t", Status: evidence.CaseStatusFailed}}}
			git := &fakeBaselineGit{repo: "/main", base: "main", revs: map[string]string{"main^{commit}": "b1b1b1b1", "b1b1b1b1^{tree}": "bt"}}
			h.service.Base = NewBaseline(git, h.service.Runner, "/home/state/base")

			run, err := h.service.Test(context.Background(), RecordRequest{Dir: recordRoot})
			if err != nil {
				t.Fatalf("Test: %v", err)
			}
			if !reflect.DeepEqual(h.executor.dirs, tt.wantHost) {
				t.Errorf("ran on the host in %q, want %q", h.executor.dirs, tt.wantHost)
			}
			if !reflect.DeepEqual(containers.images, tt.wantImages) {
				t.Errorf("opened containers of %q, want %q", containers.images, tt.wantImages)
			}
			if unit := run.Tests[0]; unit.State != tt.wantState || unit.Result != string(Failed) {
				t.Errorf("unit = %s and %s, want failed and %s", unit.Result, unit.State, tt.wantState)
			}
			if !reflect.DeepEqual(run.Verdict, tt.wantVerdict) {
				t.Errorf("verdict = %+v, want %+v", run.Verdict, tt.wantVerdict)
			}
			if len(run.Warnings) != 1 || !strings.HasPrefix(run.Warnings[0], tt.wantWarning) {
				t.Errorf("warnings = %q, want one starting with %q", run.Warnings, tt.wantWarning)
			}
		})
	}
}

// A run keeps the workspace it was planned with: settings that break while it
// starts must not move its tests to the host.
func TestTestKeepsThePlannedWorkspace(t *testing.T) {
	h := newHarness(t)
	path := recordRoot + "/" + config.SettingsFile
	h.files.write(path, []byte(`{"tests": {"lint": {"mode": "in-process", "command": "lint-cmd"}}, "workspace": {"image": "worktree-image"}}`))
	containers := &fakeContainers{session: &fakeSession{}}
	h.service.Runner.Containers = containers
	h.service.Runner.Changes = breakingChanges{func() { h.files.write(path, []byte("{")) }}
	runs, err := runTests(context.Background(), h.service.Runner, Request{Dir: recordRoot}, nil, &fakeObserver{})
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if len(h.executor.dirs) != 0 || !reflect.DeepEqual(containers.images, []string{"worktree-image"}) {
		t.Fatalf("ran on the host in %q and in containers of %q, want only worktree-image; tests %+v", h.executor.dirs, containers.images, runs)
	}
}

// breakingChanges changes the worktree once the settings were read.
type breakingChanges struct{ change func() }

func (c breakingChanges) Changes(context.Context, string) (string, []string, error) {
	c.change()
	return "", nil, nil
}

// A settings file that is there but cannot be opened is not a missing one.
func TestWorkspaceReportsUnreadableSettings(t *testing.T) {
	for _, tt := range []struct {
		err     error
		wantErr bool
	}{{fs.ErrNotExist, false}, {fs.ErrPermission, true}} {
		ws, err := Tester{Files: brokenFiles{tt.err}}.Workspace(root, "/repo")
		if ws != nil || (err != nil) != tt.wantErr {
			t.Errorf("Workspace with %v = %+v, %v; want an error: %v", tt.err, ws, err, tt.wantErr)
		}
	}
}

type brokenFiles struct{ err error }

func (f brokenFiles) ReadFile(string) ([]byte, error) { return nil, f.err }
