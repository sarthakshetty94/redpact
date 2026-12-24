package docker

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeDocker puts a docker command on PATH that logs the engine it was
// aimed at, and returns what reads the log.
func fakeDocker(t *testing.T) func() []string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := `#!/bin/sh
echo "$DOCKER_HOST|$DOCKER_CONTEXT|$DOCKER_TLS|$DOCKER_TLS_VERIFY|$DOCKER_CERT_PATH $1" >> '` + log + `'
case "$1" in
compose) echo '{"services": {}}' ;;
create) echo c1 ;;
inspect) case "$*" in *ExitCode*) echo 0 ;; *) echo '{}' ;; esac ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("no docker command ran: %v", err)
		}
		_ = os.Remove(log)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

func TestEveryCommandGoesToTheEngine(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///nonexistent/dead.sock")
	t.Setenv("DOCKER_CONTEXT", "other")
	t.Setenv("DOCKER_TLS_VERIFY", "1")
	t.Setenv("DOCKER_CERT_PATH", "/other")
	log := fakeDocker(t)
	ctx := context.Background()
	hosts := []struct {
		name string
		host Host
		want string
	}{
		{"a socket", Host{Addr: "unix:///d.sock"}, "unix:///d.sock|||| "},
		{"TLS", Host{Addr: "tcp://b:2376", TLS: &TLS{Dir: "/certs"}}, "tcp://b:2376||1||/certs "},
		{"checked TLS", Host{Addr: "tcp://b:2376", TLS: &TLS{Dir: "/certs", Verify: true}}, "tcp://b:2376||1|1|/certs "},
		{"a context", Host{Context: "build", Addr: "tcp://b:2376", TLS: &TLS{Dir: "/certs"}}, "|build||| "},
	}
	for _, tt := range hosts {
		t.Run(tt.name, func(t *testing.T) {
			d := Docker{SnapshotDir: t.TempDir(), Engine: func(context.Context) (Host, error) { return tt.host, nil }}
			calls := map[string]func() error{
				"run":     func() error { return d.StartContainer(ctx, "c1") },
				"logs":    func() error { d.Logs(ctx, "c1", 1); return nil },
				"exec":    func() error { _, err := d.ExecShell(ctx, "c1", "/", nil, "true", io.Discard); return err },
				"copy":    func() error { return d.CopyOut(ctx, "c1", "/", "a.xml", t.TempDir()) },
				"volume":  func() error { return d.Volume("c1", "/w").SetMarker(ctx, "tree") },
				"compose": func() error { _, err := (Reader{Host: tt.host}).Read(ctx, "compose.yml", t.TempDir()); return err },
				"snapshot": func() error {
					_, err := d.Start(ctx, Spec{Image: "img", Labels: map[string]string{}, Snapshot: &Snapshot{Volume: "/data", Cache: "c"}})
					return err
				},
			}
			for name, call := range calls {
				if err := call(); err != nil {
					t.Errorf("%s: %v", name, err)
				}
				for _, line := range log() {
					if !strings.HasPrefix(line, tt.want) {
						t.Errorf("%s ran docker with %q, want %q", name, line, tt.want)
					}
				}
			}
		})
	}
}

func TestNoEngineRunsNothing(t *testing.T) {
	down := errors.New("no Docker host answered")
	d := Docker{Engine: func(context.Context) (Host, error) { return Host{}, down }}
	if err := d.Remove(context.Background(), "c1"); !errors.Is(err, down) {
		t.Errorf("Remove error = %v, want %v", err, down)
	}
	if _, err := d.Volume("c1", "/w").Marker(context.Background()); !errors.Is(err, down) {
		t.Errorf("Marker error = %v, want %v", err, down)
	}
}

func TestSocket(t *testing.T) {
	const usual = "/var/run/docker.sock"
	tests := []struct{ addr, goos, want string }{
		{"unix:///run/user/1000/docker.sock", "linux", "/run/user/1000/docker.sock"},
		{"unix:///run/podman/podman.sock", "linux", "/run/podman/podman.sock"},
		{"unix:///home/me/.docker/desktop/docker.sock", "linux", usual},
		{"unix:///Users/me/.orbstack/run/docker.sock", "darwin", usual},
		{"tcp://build:2375", "linux", usual},
		{"", "linux", usual},
	}
	for _, tt := range tests {
		if got := (Host{Addr: tt.addr}).socket(tt.goos); got != tt.want {
			t.Errorf("socket of %q on %s = %q, want %q", tt.addr, tt.goos, got, tt.want)
		}
	}
}

func TestFinderEngine(t *testing.T) {
	var pings int
	var answer error
	f := &Finder{Env: fakeEnv(nil, nil), Override: "tcp://build:2375", Ping: func(context.Context, Host) error { pings++; return answer }}
	ctx := context.Background()
	for range 3 {
		if h, err := f.Engine(ctx); err != nil || h.Addr != "tcp://build:2375" {
			t.Fatalf("Engine = %+v, %v", h, err)
		}
	}
	if pings != 1 {
		t.Errorf("an engine that just answered was asked %d times, want once", pings)
	}

	answer = context.DeadlineExceeded
	f.asked = time.Time{}
	if _, err := f.Engine(ctx); err != nil {
		t.Errorf("a slow engine was given up: %v", err)
	}
	if _, err := f.Host(ctx); err == nil {
		t.Error("Host named an engine that does not answer")
	}

	answer = nil
	if _, err := f.Host(ctx); err != nil {
		t.Fatal(err)
	}
	answer = errors.New("refused")
	f.asked = time.Time{}
	if _, err := f.Engine(ctx); err == nil {
		t.Error("an engine that is gone was kept")
	}
}

func TestFinderPortHost(t *testing.T) {
	remote := map[string]string{"DOCKER_HOST": "tcp://build:2375"}
	tests := []struct {
		name      string
		vars      map[string]string
		override  string
		up        string
		want      string
		wantPings int
	}{
		{name: "only sockets", want: "127.0.0.1"},
		{name: "docker.host", vars: remote, override: "tcp://10.0.0.5:2375", want: "10.0.0.5"},
		{name: "DOCKER_HOST answers", vars: remote, up: "tcp://build:2375", want: "build", wantPings: 1},
		{name: "DOCKER_HOST is dead", vars: remote, up: "unix:///var/run/docker.sock", want: "127.0.0.1", wantPings: 2},
		{name: "nothing answers yet", vars: remote, want: "build", wantPings: 1 + len(defaults)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pings := 0
			f := &Finder{Env: fakeEnv(tt.vars, nil), Override: tt.override, Ping: func(_ context.Context, h Host) error {
				pings++
				if h.Addr == tt.up {
					return nil
				}
				return errors.New("refused")
			}}
			if got := f.PortHost(context.Background()); got != tt.want || pings != tt.wantPings {
				t.Errorf("PortHost = %q after %d pings, want %q after %d", got, pings, tt.want, tt.wantPings)
			}
		})
	}
}

func TestFinderConfigured(t *testing.T) {
	if h := (&Finder{Env: fakeEnv(nil, nil)}).Configured(); h != (Host{}) {
		t.Errorf("Configured without a setting = %+v", h)
	}
	vars := map[string]string{"DOCKER_TLS_VERIFY": "1", "DOCKER_CERT_PATH": "/certs"}
	h := (&Finder{Env: fakeEnv(vars, nil), Override: "tcp://build:2376"}).Configured()
	if h.Addr != "tcp://build:2376" || h.TLS == nil || *h.TLS != (TLS{Dir: "/certs", Verify: true}) {
		t.Errorf("Configured = %+v, TLS %+v", h, h.TLS)
	}
}

func TestPingTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.StartTLS()
	defer srv.Close()
	addr := "tcp://" + srv.Listener.Addr().String()
	certs, empty := t.TempDir(), t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(certs, "ca.pem"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		host Host
		ok   bool
	}{
		{"a trusted certificate", Host{Addr: addr, TLS: &TLS{Dir: certs, Verify: true}}, true},
		// The Docker CLI refuses to start without ca.pem.
		{"no ca.pem", Host{Addr: addr, TLS: &TLS{Dir: empty}}, false},
		{"no ca.pem in a context", Host{Context: "x", Addr: addr, TLS: &TLS{Dir: empty}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Ping(context.Background(), tt.host); (err == nil) != tt.ok {
				t.Errorf("Ping = %v, want ok %v", err, tt.ok)
			}
		})
	}
}

func TestPingSSHAsksThroughTheCommand(t *testing.T) {
	log := fakeDocker(t)
	if err := Ping(context.Background(), Host{Addr: "ssh://me@build"}); err != nil {
		t.Fatal(err)
	}
	if got := log(); !slices.Equal(got, []string{"ssh://me@build|||| version"}) {
		t.Errorf("docker ran as %q", got)
	}
}
