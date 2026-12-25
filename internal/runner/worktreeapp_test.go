package runner

import (
	"context"
	"maps"
	"slices"
	"strconv"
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

func newWorktreeApps(settings string) (*WorktreeApps, baseFixture, *touched, *[]string) {
	f := newBaseFixture()
	f.files.m[appWorktree+"/.redpact/settings.json"] = settings
	uses, locks := &touched{}, &[]string{}
	session := &appSession{}
	return &WorktreeApps{Apps: f.apps, Uses: uses, Lock: func(id string) (func(), error) {
		session.Lock()
		*locks = append(*locks, "lock "+id)
		return func() { *locks = append(*locks, "unlock "+id); session.Unlock() }, nil
	}, Services: SessionServices{Engine: f.engine, Home: "h1", Runs: session, TryLock: func(string) (func(), bool, error) {
		return session.Unlock, session.TryLock(), nil
	}}}, f, uses, locks
}

// appSession is a checkout's session lock and the runs that are active.
type appSession struct {
	sync.Mutex
	active []Run
}

func (s *appSession) Live(string) bool       { return false }
func (s *appSession) Active() ([]Run, error) { return s.active, nil }

func sessionOf(apps *WorktreeApps) *appSession { return apps.Services.Runs.(*appSession) }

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
	// session's lock.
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
	// The services stop with it and keep their data for the next start.
	if left := f.engine.states(); !maps.Equal(left, map[string]string{"db1": "exited"}) {
		t.Errorf("containers = %v, want the stopped service alone", left)
	}
	if f.deps.stopped == 0 {
		t.Error("the project still counts the services as started")
	}
	if got, err = apps.Start(ctx, appWorktree); err != nil || got.State != checkout.BaseAppStateRunning {
		t.Fatalf("Start after Stop = %+v, %v", got, err)
	}
	if left := f.engine.states(); left["db1"] != "running" || len(left) != 2 {
		t.Errorf("containers = %v, want the same service running again", left)
	}
}

// A run that uses the session keeps its services; the app stops all the same.
func TestWorktreeAppStopLeavesARunItsServices(t *testing.T) {
	tests := []struct {
		name string
		use  func(s *appSession)
	}{
		{name: "a run holds the session", use: func(s *appSession) { s.Lock() }},
		{name: "a run is queued", use: func(s *appSession) { s.active = []Run{{ID: "r", Checkout: evidence.CheckoutID(appWorktree)}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps, f, _, _ := newWorktreeApps(baseAppSettings)
			if _, err := apps.Start(t.Context(), appWorktree); err != nil {
				t.Fatal(err)
			}
			tt.use(sessionOf(apps))
			got, err := apps.Stop(t.Context(), appWorktree)
			if err != nil || got.State != checkout.BaseAppStateStopped {
				t.Fatalf("Stop = %+v, %v", got, err)
			}
			if left := f.engine.states(); !maps.Equal(left, map[string]string{"db1": "running"}) {
				t.Errorf("containers = %v, want the service running alone", left)
			}
		})
	}
}

// within fails the test when do takes so long that it must be stuck.
func within(t *testing.T, what string, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what + " is stuck")
	}
}

// A stop that arrives while the app starts takes down whatever the start
// had made, though the start itself held the session.
func TestWorktreeAppStopWhileStarting(t *testing.T) {
	for _, when := range []string{"services", "build"} {
		t.Run(when, func(t *testing.T) {
			apps, f, _, _ := newWorktreeApps(baseAppSettings)
			var background sync.WaitGroup
			apps.Apps.Go = func(run func()) { background.Go(run) }
			reached := make(chan struct{})
			block := func(ctx context.Context) { close(reached); <-ctx.Done() }
			if when == "build" {
				f.engine.onBuild = block
			} else {
				f.deps.onStart = block
			}
			if got, err := apps.Start(t.Context(), appWorktree); err != nil || got.State != checkout.BaseAppStateStarting {
				t.Fatalf("Start = %+v, %v", got, err)
			}
			within(t, "the start", func() { <-reached })
			within(t, "the stop", func() {
				if got, err := apps.Stop(t.Context(), appWorktree); err != nil || got.State != checkout.BaseAppStateStopped {
					t.Errorf("Stop = %+v, %v", got, err)
				}
			})
			background.Wait()
			if left := f.engine.states(); !maps.Equal(left, map[string]string{"db1": "exited"}) {
				t.Errorf("containers = %v, want the stopped service alone", left)
			}
		})
	}
}

// A start waits for the run that holds the session. Stopping it must not
// wait for that run, nor may the start go on once the run ends.
func TestWorktreeAppStopWhileWaitingForARun(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(baseAppSettings)
	var background sync.WaitGroup
	apps.Apps.Go = func(run func()) { background.Go(run) }
	session := sessionOf(apps)
	session.Lock()
	if _, err := apps.Start(t.Context(), appWorktree); err != nil {
		t.Fatal(err)
	}
	within(t, "the stop", func() {
		if got, err := apps.Stop(t.Context(), appWorktree); err != nil || got.State != checkout.BaseAppStateStopped {
			t.Errorf("Stop = %+v, %v", got, err)
		}
	})
	within(t, "the canceled start", background.Wait)
	session.Unlock()
	if len(f.deps.requests) != 0 || len(f.engine.running()) != 0 {
		t.Errorf("the canceled start made %v", f.engine.running())
	}
	within(t, "the session", func() { session.Lock(); defer session.Unlock() })
}

// A start asked for while a stop waits for the one before it wins.
func TestWorktreeAppStartDuringStop(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(baseAppSettings)
	var background sync.WaitGroup
	apps.Apps.Go = func(run func()) { background.Go(run) }
	reached, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.engine.onBuild = func(context.Context) { once.Do(func() { close(reached); <-release }) }
	if _, err := apps.Start(t.Context(), appWorktree); err != nil {
		t.Fatal(err)
	}
	<-reached
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if _, err := apps.Stop(context.Background(), appWorktree); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()
	id := evidence.CheckoutID(appWorktree)
	within(t, "the stop's cancel", func() {
		for {
			apps.mu.Lock()
			gone := apps.tries[id] == nil
			apps.mu.Unlock()
			if gone {
				return
			}
			time.Sleep(time.Millisecond)
		}
	})
	if _, err := apps.Start(t.Context(), appWorktree); err != nil {
		t.Fatal(err)
	}
	within(t, "the stop", func() { <-stopped })
	close(release)
	within(t, "the start", background.Wait)
	got, err := apps.Get(t.Context(), appWorktree)
	if err != nil || got.State != checkout.BaseAppStateRunning || f.engine.states()["db1"] != "running" {
		t.Errorf("Get = %+v, %v with %v; want the app and its service running", got, err, f.engine.states())
	}
}

// A run that removes or replaces the session's services while the app is
// built leaves no app behind that lost them.
func TestWorktreeAppLosesItsServicesWhileStarting(t *testing.T) {
	tests := []struct {
		name string
		lose func(e *fakeBaseEngine)
		want map[string]string
	}{
		{name: "a full run removes them", lose: func(e *fakeBaseEngine) { _ = e.Remove(context.Background(), "db1") }, want: map[string]string{}},
		{name: "a run replaces them", want: map[string]string{"db9": "running"}, lose: func(e *fakeBaseEngine) {
			e.mu.Lock()
			defer e.mu.Unlock()
			c := e.containers["db1"]
			delete(e.containers, "db1")
			c.ID = "db9"
			e.containers["db9"] = c
		}},
	}
	for _, tt := range tests {
		for _, code := range []int{0, 137} {
			t.Run(tt.name+" "+strconv.Itoa(code), func(t *testing.T) {
				apps, f, _, _ := newWorktreeApps(baseAppSettings)
				session := sessionOf(apps)
				f.engine.buildCode = code
				f.engine.onBuild = func(context.Context) { session.Lock(); tt.lose(f.engine) }
				got, err := apps.Start(t.Context(), appWorktree)
				if err != nil || got.State != checkout.BaseAppStateFailed || got.Detail != errServicesGone.Error() {
					t.Errorf("Start = %+v, %v", got, err)
				}
				if left := f.engine.states(); !maps.Equal(left, tt.want) {
					t.Errorf("containers = %v, want %v", left, tt.want)
				}
			})
		}
	}
}

func TestWorktreeAppFailedStartStopsItsServices(t *testing.T) {
	apps, f, _, _ := newWorktreeApps(baseAppSettings)
	f.engine.buildCode = 2
	if got, err := apps.Start(t.Context(), appWorktree); err != nil || got.State != checkout.BaseAppStateFailed {
		t.Fatalf("Start = %+v, %v", got, err)
	}
	if left := f.engine.states(); !maps.Equal(left, map[string]string{"db1": "exited"}) {
		t.Errorf("containers = %v, want the stopped service alone", left)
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
