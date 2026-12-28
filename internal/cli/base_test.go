package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/wo658/redpact/internal/api"
)

type fakeBases struct {
	calls []string
	out   api.BaseOutput
	err   error
}

func (f *fakeBases) Get(_ context.Context, dir string) (api.BaseOutput, error) {
	f.calls = append(f.calls, "get "+dir)
	return f.out, f.err
}

func (f *fakeBases) Set(_ context.Context, dir, branch string) (api.BaseOutput, error) {
	f.calls = append(f.calls, "set "+dir+" "+branch)
	return f.out, f.err
}

func TestBase(t *testing.T) {
	var develop api.BaseOutput
	if err := json.Unmarshal([]byte(`{"ok": true, "repoId": "r1", "base": "develop", "chosen": true, "branches": ["develop", "main"]}`), &develop); err != nil {
		t.Fatal(err)
	}
	refused := func(code string) api.BaseOutput {
		return api.BaseOutput{Error: &api.Problem{Code: code, Message: "x"}}
	}
	tests := []struct {
		name     string
		args     []string
		bases    fakeBases
		wantCall string
		wantCode int
		wantOut  string
	}{
		{name: "reads it", bases: fakeBases{out: develop}, wantCall: "get /wt", wantOut: `"base": "develop"`},
		{name: "picks one", args: []string{"develop"}, bases: fakeBases{out: develop}, wantCall: "set /wt develop", wantOut: `"chosen": true`},
		{name: "leaves it to Redpact", args: []string{"--auto"}, bases: fakeBases{out: develop}, wantCall: "set /wt ", wantOut: `"ok": true`},
		{name: "no such branch", args: []string{"nope"}, bases: fakeBases{out: refused("invalid_request")}, wantCall: "set /wt nope", wantCode: ExitInput, wantOut: `"invalid_request"`},
		{name: "outside a worktree", bases: fakeBases{out: refused("no_worktree")}, wantCall: "get /wt", wantCode: ExitInput, wantOut: `"no_worktree"`},
		{name: "no runtime", bases: fakeBases{err: errors.New("unreachable")}, wantCall: "get /wt", wantCode: ExitEnv, wantOut: `"internal"`},
		{name: "an unknown flag", args: []string{"--atuo"}, wantCode: ExitInput},
		{name: "an empty branch", args: []string{""}, wantCode: ExitInput},
		{name: "two branches", args: []string{"a", "b"}, wantCode: ExitInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			code := Run(context.Background(), append([]string{"base"}, tt.args...), Env{Dir: "/wt", Stdout: &stdout, Stderr: &stderr, Bases: &tt.bases})
			if code != tt.wantCode || strings.Join(tt.bases.calls, ",") != tt.wantCall || !strings.Contains(stdout.String(), tt.wantOut) {
				t.Fatalf("exit %d, calls %q, stdout %s, stderr %s", code, tt.bases.calls, stdout.String(), stderr.String())
			}
		})
	}
}

func TestBaseWithoutADataFolder(t *testing.T) {
	var stdout, stderr strings.Builder
	if code := Run(context.Background(), []string{"base"}, Env{Dir: "/wt", Stdout: &stdout, Stderr: &stderr}); code != ExitEnv || !strings.Contains(stdout.String(), `"internal"`) {
		t.Fatalf("without bases: %d %s", code, stdout.String())
	}
}
