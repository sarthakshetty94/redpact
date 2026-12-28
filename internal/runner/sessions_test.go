package runner

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/docker"
	"github.com/wo658/redpact/internal/evidence"
)

func TestSessionServicesList(t *testing.T) {
	const root = "/repo/wt"
	checkout := evidence.CheckoutID(root)
	kept := func(id, service, state, host string, ports map[int]int, owner string) docker.Container {
		return docker.Container{ID: id, State: state, Host: host, Ports: ports, Labels: map[string]string{
			docker.LabelHome: home, docker.LabelCheckout: owner, docker.LabelKind: docker.KindService,
			docker.LabelKeep: string(config.KeepSession), docker.LabelService: service,
		}}
	}
	tests := []struct {
		name       string
		containers []docker.Container
		listErr    error
		want       KeptServices
		wantErr    bool
	}{
		{
			name:       "a kept service's ports at the engine's host",
			containers: []docker.Container{kept("c1", "redis", "running", "127.0.0.1", map[int]int{6379: 49152}, checkout)},
			want:       KeptServices{Running: map[string]map[int]string{"redis": {6379: "127.0.0.1:49152"}}},
		},
		{
			name:       "an IPv6 host is bracketed",
			containers: []docker.Container{kept("c1", "pg", "running", "::1", map[int]int{5432: 5433}, checkout)},
			want:       KeptServices{Running: map[string]map[int]string{"pg": {5432: "[::1]:5433"}}},
		},
		{
			name: "stopped services are named in order, apart from running ones",
			containers: []docker.Container{
				kept("c1", "redis", "exited", "127.0.0.1", nil, checkout),
				kept("c2", "pg", "running", "127.0.0.1", map[int]int{5432: 5433}, checkout),
				kept("c3", "mysql", "exited", "127.0.0.1", nil, checkout),
			},
			want: KeptServices{Running: map[string]map[int]string{"pg": {5432: "127.0.0.1:5433"}}, Stopped: []string{"mysql", "redis"}},
		},
		{
			// A created container may hold half a snapshot; only a run,
			// which makes it anew, may use it.
			name: "unnamed, half-made and other checkouts' services are left out",
			containers: []docker.Container{
				kept("c1", "redis", "created", "127.0.0.1", nil, checkout),
				kept("c2", "", "running", "127.0.0.1", map[int]int{80: 8080}, checkout),
				kept("c3", "redis", "running", "127.0.0.1", map[int]int{6379: 49153}, "other"),
				kept("c4", "", "exited", "127.0.0.1", nil, checkout),
			},
			want: KeptServices{Running: map[string]map[int]string{}},
		},
		{name: "the engine cannot list", listErr: errors.New("docker is not running"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &fakeSessionEngine{fakeEngine: fakeEngine{containers: tt.containers, listErr: tt.listErr}}
			got, err := SessionServices{Engine: e, Home: home}.List(context.Background(), root)
			if (err != nil) != tt.wantErr {
				t.Fatalf("List error = %v, want error %v", err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("List = %v, want %v", got, tt.want)
			}
			labels := map[string]string{docker.LabelHome: home, docker.LabelCheckout: checkout,
				docker.LabelKind: docker.KindService, docker.LabelKeep: string(config.KeepSession)}
			if len(e.lists) != 1 || !reflect.DeepEqual(e.lists[0], labels) {
				t.Fatalf("listed by %v, want %v", e.lists, labels)
			}
		})
	}
}

// fakeSessionEngine publishes a started container on a new port, as docker
// does.
type fakeSessionEngine struct {
	fakeEngine
	started   []string
	failStart map[string]bool
	// stopped is guarded, since services are stopped together.
	mu       sync.Mutex
	stopped  []string
	failStop map[string]bool
}

func (f *fakeSessionEngine) StopContainer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	if f.failStop[id] {
		return errors.New("engine said no")
	}
	for i := range f.containers {
		if f.containers[i].ID == id {
			f.containers[i].State, f.containers[i].Ports = "exited", nil
		}
	}
	return nil
}

func (f *fakeSessionEngine) StartContainer(_ context.Context, id string) error {
	f.started = append(f.started, id)
	if f.failStart[id] {
		return errors.New("engine said no")
	}
	for i := range f.containers {
		if f.containers[i].ID == id {
			f.containers[i].State = "running"
			f.containers[i].Ports = map[int]int{3306: 50100 + i}
		}
	}
	return nil
}

func TestSessionServicesStart(t *testing.T) {
	const root = "/wt/ca"
	checkout := evidence.CheckoutID(root)
	kept := func(id, service, state string, ports map[int]int) docker.Container {
		return docker.Container{ID: id, State: state, Host: "localhost", Ports: ports, Labels: map[string]string{
			docker.LabelHome: home, docker.LabelCheckout: checkout, docker.LabelKind: docker.KindService,
			docker.LabelKeep: string(config.KeepSession), docker.LabelService: service,
		}}
	}
	stopped := []docker.Container{kept("c0", "mysql", "exited", nil), kept("c1", "gone", "exited", nil), kept("c2", "redis", "running", map[int]int{6379: 49152})}
	tests := []struct {
		name       string
		containers []docker.Container
		root       string
		held       bool
		lockErr    error
		listErr    error
		failStart  map[string]bool
		exits      bool
		readyIn    int
		want       KeptServices
		started    []string
		dials      []string
		wantCode   SessionCode
		wantErr    string
		untouched  bool
	}{
		{
			// "gone" left the project since: only its ports can be checked.
			name: "starts what is stopped and answers its new addresses", containers: stopped, readyIn: 2,
			want:    KeptServices{Running: map[string]map[int]string{"mysql": {3306: "localhost:50100"}, "gone": {3306: "localhost:50101"}, "redis": {6379: "localhost:49152"}}},
			started: []string{"c0", "c1"}, dials: []string{"localhost:50100", "localhost:50101"},
		},
		{
			name: "nothing is stopped", containers: stopped[2:],
			want: KeptServices{Running: map[string]map[int]string{"redis": {6379: "localhost:49152"}}},
		},
		{name: "a run or the sweeper holds the session", containers: stopped, held: true, wantCode: SessionBusy, wantErr: "in use", untouched: true},
		{name: "the lock cannot be taken", containers: stopped, lockErr: errors.New("disk full"), wantErr: "disk full", untouched: true},
		{name: "the engine cannot list", listErr: errors.New("no docker"), wantCode: SessionEngineFailed, wantErr: "no docker", untouched: true},
		{
			name: "one that cannot start does not stop the others", containers: stopped, failStart: map[string]bool{"c0": true},
			started: []string{"c0", "c1"}, dials: []string{"localhost:50101"}, wantCode: SessionNotReady, wantErr: "mysql: engine said no",
		},
		{
			name: "one that exits says why", containers: stopped[:1], exits: true,
			started: []string{"c0"}, wantCode: SessionNotReady, wantErr: "mysql: the container exited; its last log lines:\nmysqld: out of memory",
		},
		{
			name: "a repository that left its project checks ports only", root: "/wt/other",
			want: KeptServices{Running: map[string]map[int]string{"mysql": {3306: "localhost:50100"}}}, readyIn: 1,
			started: []string{"c0"}, dials: []string{"localhost:50100"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at := root
			containers := slices.Clone(tt.containers)
			if tt.root != "" {
				at = tt.root
				c := kept("c0", "mysql", "exited", nil)
				c.Labels[docker.LabelCheckout] = evidence.CheckoutID(at)
				containers = []docker.Container{c}
			}
			f := newFixture()
			// Services are waited for together; the fixture's clock is not
			// made for that.
			f.svc.Now = nil
			f.containers.exits, f.containers.readyIn = tt.exits, tt.readyIn
			e := &fakeSessionEngine{fakeEngine: fakeEngine{containers: containers, listErr: tt.listErr}, failStart: tt.failStart}
			locked := false
			used := &touches{before: func() {
				if !locked {
					t.Error("the use was recorded without the lock")
				}
			}}
			s := SessionServices{Engine: e, Home: home, Services: f.svc, Uses: used,
				TryLock: func(id string) (func(), bool, error) {
					if id != evidence.CheckoutID(at) {
						t.Errorf("locked %s", id)
					}
					if tt.held || tt.lockErr != nil {
						return nil, false, tt.lockErr
					}
					locked = true
					return func() { locked = false }, true, nil
				}}
			got, err := s.Start(context.Background(), at)
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" {
				var refused *SessionError
				_ = errors.As(err, &refused)
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || (tt.wantCode != "" && (refused == nil || refused.Code != tt.wantCode)) {
					t.Fatalf("Start error = %#v, want %s %q", err, tt.wantCode, tt.wantErr)
				}
			} else if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Start = %v, want %v", got, tt.want)
			}
			slices.Sort(f.network.dials)
			if !slices.Equal(e.started, tt.started) || !slices.Equal(f.network.dials, tt.dials) {
				t.Errorf("started %v, dialed %v; want %v, %v", e.started, f.network.dials, tt.started, tt.dials)
			}
			if touched := len(used.used) > 0; touched == tt.untouched {
				t.Errorf("uses recorded: %v", used.used)
			}
			if locked {
				t.Error("the lock is still held")
			}
			if len(e.removed) != 0 || len(f.containers.removed) != 0 {
				t.Error("a session's container was removed")
			}
			if tt.root == "" && tt.wantErr == "" && f.containers.readyIn != 0 {
				t.Error("the project's own readiness check did not run")
			}
		})
	}
}

func TestSessionServicesStop(t *testing.T) {
	const root = "/wt/ca"
	checkout := evidence.CheckoutID(root)
	kept := func(id, service, state string) docker.Container {
		return docker.Container{ID: id, State: state, Ports: map[int]int{3306: 49152}, Labels: map[string]string{
			docker.LabelHome: home, docker.LabelCheckout: checkout, docker.LabelKind: docker.KindService,
			docker.LabelKeep: string(config.KeepSession), docker.LabelService: service,
		}}
	}
	services := []docker.Container{kept("c0", "mysql", "running"), kept("c1", "redis", "running"), kept("c2", "web", "exited")}
	tests := []struct {
		name     string
		held     bool
		lockErr  error
		runs     fakeRuns
		listErr  error
		failStop map[string]bool
		stopped  []string
		wantCode SessionCode
		wantErr  string
	}{
		{name: "stops what runs and keeps the containers", stopped: []string{"c0", "c1"}},
		{name: "a run or the sweeper holds the session", held: true, wantCode: SessionBusy, wantErr: "in use"},
		{name: "a run of the checkout is queued", runs: fakeRuns{active: []Run{{Checkout: checkout}}}, wantCode: SessionBusy, wantErr: "a run needs"},
		{name: "a run of the worktree is queued", runs: fakeRuns{active: []Run{{Worktree: root}}}, wantCode: SessionBusy, wantErr: "a run needs"},
		{name: "another worktree's run", runs: fakeRuns{active: []Run{{Checkout: "other", Worktree: "/other"}}}, stopped: []string{"c0", "c1"}},
		{name: "the runs cannot be listed", runs: fakeRuns{err: errors.New("disk on fire")}, wantErr: "disk on fire"},
		{name: "the lock cannot be taken", lockErr: errors.New("disk full"), wantErr: "disk full"},
		{name: "the engine cannot list", listErr: errors.New("no docker"), wantCode: SessionEngineFailed, wantErr: "no docker"},
		{name: "one that cannot stop does not keep the others up", failStop: map[string]bool{"c0": true}, stopped: []string{"c0", "c1"}, wantCode: SessionNotStopped, wantErr: "mysql: engine said no"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &fakeSessionEngine{fakeEngine: fakeEngine{containers: slices.Clone(services), listErr: tt.listErr}, failStop: tt.failStop}
			locked := false
			s := SessionServices{Engine: e, Home: home, Runs: tt.runs, TryLock: func(id string) (func(), bool, error) {
				if id != checkout {
					t.Errorf("locked %s", id)
				}
				if tt.held || tt.lockErr != nil {
					return nil, false, tt.lockErr
				}
				locked = true
				return func() { locked = false }, true, nil
			}}
			got, err := s.Stop(context.Background(), root)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if want := (KeptServices{Running: map[string]map[int]string{}, Stopped: []string{"mysql", "redis", "web"}}); !reflect.DeepEqual(got, want) {
					t.Errorf("Stop = %v, want %v", got, want)
				}
			} else {
				var refused *SessionError
				if errors.As(err, &refused) != (tt.wantCode != "") || refused != nil && refused.Code != tt.wantCode || err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Stop error = %v, want %s %q", err, tt.wantCode, tt.wantErr)
				}
			}
			slices.Sort(e.stopped)
			if !slices.Equal(e.stopped, tt.stopped) {
				t.Errorf("stopped %v, want %v", e.stopped, tt.stopped)
			}
			if locked {
				t.Error("the lock is still held")
			}
			if len(e.removed) != 0 {
				t.Error("a session's container was removed")
			}
		})
	}
}
