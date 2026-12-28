package runner

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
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

func newWorktreeApps(settings string) (*WorktreeApps, baseFixture, *touched, *[]string) {
	f := newBaseFixture()
	f.files.m[appWorktree+"/.redpact/settings.json"] = settings
	uses, locks := &touched{}, &[]string{}
	return &WorktreeApps{Apps: f.apps, Uses: uses, Lock: func(id string) (func(), error) {
		*locks = append(*locks, "lock "+id)
		return func() { *locks = append(*locks, "unlock "+id) }, nil
	}, StopServices: func(context.Context, string) (KeptServices, error) { return KeptServices{}, nil }}, f, uses, locks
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
		docker.LabelWorktree: appWorktree, docker.LabelKeep: string(config.KeepSession)}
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
	if left := f.engine.running(); slices.Contains(left, "app2") {
		t.Errorf("containers = %v, want no app", left)
	}
}

// Stopping the app stops the session's services too, but a run that uses
// them keeps them: the app stops all the same and the caller learns why.
func TestWorktreeAppStopsTheServices(t *testing.T) {
	busy := &SessionError{Code: SessionBusy, Err: errors.New("in use")}
	for _, tt := range []struct {
		name string
		err  error
	}{{name: "with the app"}, {name: "not while a run uses them", err: busy}} {
		t.Run(tt.name, func(t *testing.T) {
			apps, f, _, _ := newWorktreeApps(baseAppSettings)
			ctx := context.Background()
			var stopped []string
			apps.StopServices = func(_ context.Context, root string) (KeptServices, error) {
				if slices.Contains(f.engine.running(), "app1") {
					t.Error("the services stopped before the app")
				}
				stopped = append(stopped, root)
				return KeptServices{}, tt.err
			}
			// A restart replaces the app alone.
			for range 2 {
				if _, err := apps.Start(ctx, appWorktree); err != nil {
					t.Fatal(err)
				}
			}
			if len(stopped) != 0 {
				t.Fatal("a restart stopped the services")
			}
			if _, err := apps.Stop(ctx, appWorktree); !errors.Is(err, tt.err) {
				t.Fatalf("Stop error = %v, want %v", err, tt.err)
			}
			if !slices.Equal(stopped, []string{appWorktree}) {
				t.Errorf("stopped the services of %v", stopped)
			}
			if got, err := apps.Get(ctx, appWorktree); err != nil || got.State != checkout.BaseAppStateStopped {
				t.Errorf("Get = %+v, %v, want it stopped", got, err)
			}
		})
	}
}

// A start under way holds the session while it brings services up, so a
// stop lets it end first instead of finding the session busy.
func TestWorktreeAppStopWaitsForACanceledStart(t *testing.T) {
	apps, _, _, _ := newWorktreeApps(baseAppSettings)
	ctx := context.Background()
	entered, release := make(chan struct{}), make(chan struct{})
	ended := make(chan struct{})
	apps.Lock = func(string) (func(), error) {
		close(entered)
		<-release
		return func() {}, nil
	}
	apps.Apps.Go = func(run func()) {
		go func() {
			run()
			close(ended)
		}()
	}
	apps.StopServices = func(context.Context, string) (KeptServices, error) {
		select {
		case <-ended:
		default:
			t.Error("the services stopped while the start held the session")
		}
		return KeptServices{}, nil
	}
	if _, err := apps.Start(ctx, appWorktree); err != nil {
		t.Fatal(err)
	}
	<-entered
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	if got, err := apps.Stop(ctx, appWorktree); err != nil || got.State != checkout.BaseAppStateStopped {
		t.Fatalf("Stop = %+v, %v", got, err)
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
