package runner

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/docker"
	"github.com/wo658/redpact/internal/evidence"
)

const appWorktree = "/wt/feature"

type touched []string

func (u *touched) Touch(checkout string) error {
	*u = append(*u, checkout)
	return nil
}

// fakeAppCode is what a worktree holds: its state now, the one a read that may
// be old answers with, and the tree of the commit at HEAD.
type fakeAppCode struct {
	mu        sync.Mutex
	now, kept evidence.SourceState
	head      string
	err       error
}

func (c *fakeAppCode) Source(context.Context, string) (evidence.SourceState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept, c.err
}

func (c *fakeAppCode) SourceNow(context.Context, string) (evidence.SourceState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kept = c.now
	return c.now, c.err
}

func (c *fakeAppCode) Resolve(_ context.Context, _, rev string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rev != "HEAD^{tree}" {
		return "", errors.New("asked for " + rev)
	}
	return c.head, c.err
}

// edit leaves uncommitted changes that make the worktree's tree tree.
func (c *fakeAppCode) edit(tree string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now.Changes, c.now.Tree = "edited", tree
	c.kept = c.now
}

// commit commits everything the worktree holds, as tree.
func (c *fakeAppCode) commit(commit, tree string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = evidence.SourceState{Commit: commit, Tree: tree}
	c.kept, c.head = c.now, tree
}

func codeOf(s *WorktreeApps) *fakeAppCode { return s.Sources.(*fakeAppCode) }

func newWorktreeApps(settings string) (*WorktreeApps, baseFixture, *touched, *[]string) {
	f := newBaseFixture()
	f.files.m[appWorktree+"/.redpact/settings.json"] = settings
	uses, locks := &touched{}, &[]string{}
	code := &fakeAppCode{}
	code.commit("c1", "t1")
	return &WorktreeApps{Apps: f.apps, Uses: uses, Sources: code, Git: code, Lock: func(id string) (func(), error) {
		*locks = append(*locks, "lock "+id)
		return func() { *locks = append(*locks, "unlock "+id) }, nil
	}}, f, uses, locks
}

func TestWorktreeAppRunsTheWorktreesFiles(t *testing.T) {
	apps, f, uses, locks := newWorktreeApps(baseAppSettings)
	ctx := context.Background()
	id := evidence.CheckoutID(appWorktree)
	got, err := apps.Start(ctx, appWorktree)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Declared || got.State != checkout.BaseAppStateRunning || got.URL != "http://localhost:50001" {
		t.Fatalf("Start = %+v", got)
	}
	if !slices.Equal(*f.copies, []string{"app1 from " + appWorktree}) || len(f.git.detached) != 0 {
		t.Errorf("copies = %v, detached = %v; want the worktree as it is", *f.copies, f.git.detached)
	}
	// The labels of a session let the sweep and a release find it.
	labels := map[string]string{docker.LabelHome: "h1", docker.LabelKind: docker.KindApp, docker.LabelCheckout: id,
		docker.LabelWorktree: appWorktree, docker.LabelKeep: string(config.KeepSession),
		docker.LabelCommit: "c1", docker.LabelTree: "t1"}
	if spec := f.engine.specs[0]; !maps.Equal(spec.Labels, labels) || spec.Name != docker.AppContainer("h1", id) {
		t.Errorf("container = %+v", spec)
	}
	// It shares the services the session keeps, so it takes them under the
	// session's lock and leaves them running.
	if req := f.deps.requests[0]; !req.Keep || req.Root != appWorktree || len(req.Labels) != 0 {
		t.Errorf("services request = %+v", req)
	}
	if !slices.Equal(*locks, []string{"lock " + id, "unlock " + id}) || !slices.Contains(*uses, id) {
		t.Errorf("locks = %v, uses = %v", *locks, *uses)
	}

	// Starting again runs the files as they are now, in place of the old app.
	if got, err = apps.Start(ctx, appWorktree); err != nil || got.URL != "http://localhost:50003" && got.URL != "http://localhost:50002" {
		t.Fatalf("second Start = %+v, %v", got, err)
	}
	if left := f.engine.running(); slices.Contains(left, "app1") || !slices.Contains(left, "app2") {
		t.Errorf("containers = %v, want only the new app", left)
	}

	if got, err = apps.Stop(ctx, appWorktree); err != nil || got.State != checkout.BaseAppStateStopped || got.URL != "" {
		t.Fatalf("Stop = %+v, %v", got, err)
	}
	if left := f.engine.running(); slices.Contains(left, "app2") || !slices.Contains(left, "db1") {
		t.Errorf("containers = %v, want the services alone", left)
	}
}

func TestWorktreeAppStates(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		start    bool
		setup    func(f baseFixture)
		after    func(f baseFixture)
		declared bool
		state    checkout.BaseAppState
		detail   string
	}{
		{name: "no app", settings: `{"tests": {"u": {"mode": "in-process", "command": "x"}}, "workspace": {"image": "node:24"}}`, state: checkout.BaseAppStateStopped},
		{name: "no workspace", settings: `{"tests": {"u": {"mode": "in-process", "command": "x"}}, "app": {"command": "npm start"}}`, state: checkout.BaseAppStateStopped},
		{name: "not started", settings: baseAppSettings, declared: true, state: checkout.BaseAppStateStopped},
		{name: "a build that fails", settings: baseAppSettings, start: true, setup: func(f baseFixture) { f.engine.buildCode = 2 },
			declared: true, state: checkout.BaseAppStateFailed, detail: "the build exited with code 2:"},
		{name: "an app that exits later", settings: baseAppSettings, start: true, after: func(f baseFixture) { f.engine.dies = true },
			declared: true, state: checkout.BaseAppStateFailed, detail: "the app exited:\nError: Cannot find module 'next'"},
		{name: "stopped by the sweep", settings: baseAppSettings, start: true, after: func(f baseFixture) {
			c := f.engine.containers["app1"]
			c.State = "exited"
			f.engine.containers["app1"] = c
		}, declared: true, state: checkout.BaseAppStateStopped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps, f, _, _ := newWorktreeApps(tt.settings)
			ctx := context.Background()
			if tt.setup != nil {
				tt.setup(f)
			}
			if tt.start {
				if _, err := apps.Start(ctx, appWorktree); err != nil {
					t.Fatal(err)
				}
			}
			if tt.after != nil {
				tt.after(f)
			}
			got, err := apps.Get(ctx, appWorktree)
			if err != nil {
				t.Fatal(err)
			}
			if got.Declared != tt.declared || got.State != tt.state || !strings.HasPrefix(got.Detail, tt.detail) || got.URL != "" {
				t.Errorf("Get = %+v", got)
			}
		})
	}
}

// It gets the values this machine keeps for its repository, like the tests
// and the base branch app, and shows none of them.
func TestWorktreeAppGetsLocalValuesAndHidesThem(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(baseAppSettings)
	locals := &fakeLocals{values: map[string]string{"API_KEY": "module 'next'"}}
	apps.Apps.Locals = locals
	ctx := context.Background()
	if _, err := apps.Start(ctx, appWorktree); err != nil {
		t.Fatal(err)
	}
	if req := f.deps.requests[0]; !maps.Equal(req.Locals, locals.values) {
		t.Errorf("services got %v", req.Locals)
	}
	f.engine.dies = true
	got, err := apps.Get(ctx, appWorktree)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != checkout.BaseAppStateFailed || strings.Contains(got.Detail, "module 'next'") {
		t.Errorf("Get = %+v, want a failure without the value", got)
	}
}

const rebuildingAppSettings = `{"tests": {"u": {"mode": "in-process", "command": "x"}},
  "workspace": {"image": "node:24"},
  "app": {"build": "npm ci", "command": "npm start", "rebuildOnCommit": true}}`

func TestWorktreeAppSaysWhenItsSourceChanged(t *testing.T) {
	tests := []struct {
		name  string
		after func(t *testing.T, apps *WorktreeApps, f baseFixture)
		want  bool
	}{
		{name: "nothing changed", after: func(*testing.T, *WorktreeApps, baseFixture) {}},
		{name: "an edit", want: true, after: func(_ *testing.T, apps *WorktreeApps, _ baseFixture) { codeOf(apps).edit("t2") }},
		{name: "a commit", want: true, after: func(_ *testing.T, apps *WorktreeApps, _ baseFixture) { codeOf(apps).commit("c2", "t2") }},
		{name: "a commit of what it was built from", after: func(_ *testing.T, apps *WorktreeApps, _ baseFixture) { codeOf(apps).commit("c2", "t1") }},
		{name: "a restart after an edit", after: func(t *testing.T, apps *WorktreeApps, _ baseFixture) {
			codeOf(apps).edit("t2")
			if _, err := apps.Start(context.Background(), appWorktree); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "no recorded source", after: func(_ *testing.T, apps *WorktreeApps, f baseFixture) {
			delete(f.engine.containers["app1"].Labels, docker.LabelTree)
			codeOf(apps).edit("t2")
		}},
		{name: "source that cannot be read", after: func(_ *testing.T, apps *WorktreeApps, _ baseFixture) {
			codeOf(apps).edit("t2")
			codeOf(apps).err = errors.New("git is busy")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps, f, _, _ := newWorktreeApps(baseAppSettings)
			ctx := context.Background()
			if _, err := apps.Start(ctx, appWorktree); err != nil {
				t.Fatal(err)
			}
			tt.after(t, apps, f)
			// A new runtime knows the app by its container alone.
			fresh := &WorktreeApps{Apps: apps.Apps, Lock: apps.Lock, Uses: apps.Uses, Sources: apps.Sources, Git: apps.Git}
			for _, s := range []*WorktreeApps{apps, fresh} {
				got, err := s.Get(ctx, appWorktree)
				if err != nil || got.State != checkout.BaseAppStateRunning || got.SourceChanged != tt.want {
					t.Errorf("Get = %+v, %v; want sourceChanged %v", got, err, tt.want)
				}
			}
		})
	}
}

// The source is read before the files are copied, and afresh: one edited
// meanwhile must show as a change, not as what runs.
func TestWorktreeAppRecordsNoNewerSourceThanItCopied(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(baseAppSettings)
	code := codeOf(apps)
	code.kept = evidence.SourceState{Commit: "c0", Tree: "t0"}
	apps.Apps.Copy = func(context.Context, string, string, []string) error {
		code.edit("t2")
		return nil
	}
	got, err := apps.Start(context.Background(), appWorktree)
	if err != nil || !got.SourceChanged {
		t.Errorf("Start = %+v, %v; want a changed source", got, err)
	}
	if tree := f.engine.specs[0].Labels[docker.LabelTree]; tree != "t1" {
		t.Errorf("recorded tree = %q, want t1", tree)
	}
}

// builds counts the containers started for the worktree's app.
func (f baseFixture) builds() int {
	f.engine.mu.Lock()
	defer f.engine.mu.Unlock()
	return len(f.engine.specs)
}

func TestWorktreeAppRebuildsOnCommit(t *testing.T) {
	id := evidence.CheckoutID(appWorktree)
	ctx := context.Background()
	start := func(apps *WorktreeApps) { _, _ = apps.Start(ctx, appWorktree) }
	heard := func(apps *WorktreeApps) { apps.committed(ctx, id) }
	tests := []struct {
		name     string
		settings string
		do       func(apps *WorktreeApps, code *fakeAppCode, f baseFixture)
		builds   int
		state    checkout.BaseAppState
	}{
		{name: "a commit", builds: 2, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			start(apps)
			code.commit("c2", "t2")
			heard(apps)
			heard(apps)
		}},
		{name: "off by default", settings: baseAppSettings, builds: 1, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			start(apps)
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "staged edits", builds: 1, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			start(apps)
			code.edit("t2")
			heard(apps)
		}},
		{name: "a commit of what runs", builds: 1, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			code.edit("t2")
			start(apps)
			code.commit("c2", "t2")
			heard(apps)
			code.edit("t3")
			heard(apps)
		}},
		{name: "a commit of what runs, edited again before it was heard", builds: 1, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			code.edit("t2")
			start(apps)
			code.commit("c2", "t2")
			code.edit("t3")
			heard(apps)
		}},
		{name: "never started", builds: 0, state: checkout.BaseAppStateStopped, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "stopped by a person", builds: 1, state: checkout.BaseAppStateStopped, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			start(apps)
			_, _ = apps.Stop(ctx, appWorktree)
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "stopped by the sweep", builds: 1, state: checkout.BaseAppStateStopped, do: func(apps *WorktreeApps, code *fakeAppCode, f baseFixture) {
			start(apps)
			c := f.engine.containers["app1"]
			c.State = "exited"
			f.engine.containers["app1"] = c
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "no recorded source", builds: 1, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, f baseFixture) {
			start(apps)
			delete(f.engine.containers["app1"].Labels, docker.LabelTree)
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "commits during a build", builds: 3, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, _ baseFixture) {
			start(apps)
			copies := 0
			apps.Apps.Copy = func(context.Context, string, string, []string) error {
				if copies++; copies == 1 {
					for _, n := range []string{"3", "4", "5"} {
						code.commit("c"+n, "t"+n)
						heard(apps)
					}
				}
				return nil
			}
			code.commit("c2", "t2")
			heard(apps)
		}},
		{name: "a rebuild that fails is not retried", builds: 2, state: checkout.BaseAppStateFailed, do: func(apps *WorktreeApps, code *fakeAppCode, f baseFixture) {
			start(apps)
			f.engine.buildCode = 2
			code.commit("c2", "t2")
			heard(apps)
			f.engine.buildCode = 0
			heard(apps)
			code.edit("t3")
			heard(apps)
		}},
		{name: "a failed rebuild and a new commit", builds: 3, state: checkout.BaseAppStateRunning, do: func(apps *WorktreeApps, code *fakeAppCode, f baseFixture) {
			start(apps)
			f.engine.buildCode = 2
			code.commit("c2", "t2")
			heard(apps)
			f.engine.buildCode = 0
			code.commit("c3", "t3")
			heard(apps)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := tt.settings
			if settings == "" {
				settings = rebuildingAppSettings
			}
			apps, f, _, _ := newWorktreeApps(settings)
			tt.do(apps, codeOf(apps), f)
			got, err := apps.Get(ctx, appWorktree)
			if err != nil || got.State != tt.state {
				t.Errorf("Get = %+v, %v; want %s", got, err, tt.state)
			}
			if n := f.builds(); n != tt.builds {
				t.Errorf("built %d times, want %d", n, tt.builds)
			}
		})
	}
}

// A person's stop that lands while a commit is looked at wins.
func TestWorktreeAppStoppedWhileACommitIsRead(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(rebuildingAppSettings)
	ctx := context.Background()
	if _, err := apps.Start(ctx, appWorktree); err != nil {
		t.Fatal(err)
	}
	code := codeOf(apps)
	code.commit("c2", "t2")
	apps.Git = resolveFunc(func() string {
		_, _ = apps.Stop(ctx, appWorktree)
		return "t2"
	})
	apps.committed(ctx, evidence.CheckoutID(appWorktree))
	if got, err := apps.Get(ctx, appWorktree); err != nil || got.State != checkout.BaseAppStateStopped || f.builds() != 1 {
		t.Errorf("Get = %+v, %v after %d builds; want it stopped", got, err, f.builds())
	}
}

type resolveFunc func() string

func (f resolveFunc) Resolve(context.Context, string, string) (string, error) { return f(), nil }

func TestWorktreeAppsFollowCommits(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(rebuildingAppSettings)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := apps.Start(ctx, appWorktree); err != nil {
		t.Fatal(err)
	}
	waitBuilds := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); f.builds() < want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("built %d times, want %d", f.builds(), want)
			}
		}
	}
	// One made while no runtime was up is found without an event.
	codeOf(apps).commit("c2", "t2")
	bus := checkout.NewBus(10)
	done := make(chan struct{})
	go func() {
		apps.FollowCommits(ctx, bus)
		close(done)
	}()
	waitBuilds(2)

	codeOf(apps).commit("c3", "t3")
	bus.Publish(evidence.Event{Type: evidence.CheckoutChanged, CheckoutID: evidence.CheckoutID(appWorktree)})
	waitBuilds(3)
	cancel()
	<-done
}
