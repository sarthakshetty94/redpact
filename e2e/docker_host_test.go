package e2e_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDockerCommandsUseTheEngineDoctorNames runs a test in a workspace
// container with a stand-in docker command, so no Docker is needed.
func TestDockerCommandsUseTheEngineDoctorNames(t *testing.T) {
	binary(t)
	const dead = "DOCKER_HOST=unix:///nonexistent/dead.sock"
	tests := []struct {
		name string
		// host is config.json's docker.host.
		host bool
		// context makes the engine the current docker context's.
		context bool
		want    func(sock string) string
	}{
		{name: "docker.host wins over DOCKER_HOST", host: true,
			want: func(sock string) string { return "host=" + sock + " context=" }},
		{name: "a dead DOCKER_HOST is passed over", context: true,
			want: func(string) string { return "host= context=build" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sock := pingSocket(t)
			home, fake, dockerConfig, repo := t.TempDir(), t.TempDir(), t.TempDir(), fixture(t, "go-basic")
			log := filepath.Join(fake, "log")
			writeFile(t, fake, "docker", `#!/bin/sh
echo "host=$DOCKER_HOST context=$DOCKER_CONTEXT $1" >> "$FAKE_DOCKER_LOG"
case "$1 $2" in
"container inspect") echo "No such container" >&2; exit 1 ;;
"create "*) echo c1 ;;
"exec -i") cat > /dev/null ;;
esac
`)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.host {
				writeFile(t, home, "config.json", `{"docker": {"host": "`+sock+`"}}`)
			}
			if tt.context {
				writeFile(t, dockerConfig, "config.json", `{"currentContext": "build"}`)
				writeFile(t, dockerConfig, filepath.Join("contexts", "meta", fmt.Sprintf("%x", sha256.Sum256([]byte("build"))), "meta.json"), `{"Name": "build", "Endpoints": {"docker": {"Host": "`+sock+`"}}}`)
			}
			writeFile(t, repo, ".redpact/settings.json",
				`{"tests": {"unit": {"mode": "in-process", "command": "true"}}, "workspace": {"image": "img"}}`)
			env := gitEnv("REDPACT_HOME="+home, "REDPACT_NO_RUNTIME=1", dead, "DOCKER_CONTEXT=", "DOCKER_CONFIG="+dockerConfig,
				"FAKE_DOCKER_LOG="+log, "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"))

			doctor := redpact(t, repo, env, "doctor", "--json")
			var report struct {
				Checks []struct{ Name, Level, Detail string }
			}
			if err := json.Unmarshal([]byte(doctor.stdout), &report); err != nil {
				t.Fatalf("doctor: %v\n%s", err, doctor.stdout)
			}
			named := ""
			for _, c := range report.Checks {
				if c.Name == "docker" && c.Level == "ok" {
					named = c.Detail
				}
			}
			if named != sock {
				t.Errorf("doctor names %q, want %q", named, sock)
			}

			r := redpact(t, repo, env, "test", "unit")
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatalf("no docker command ran: %v\n%s\n%s", err, r.stdout, r.stderr)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				if want := tt.want(sock) + " "; !strings.HasPrefix(line, want) {
					t.Errorf("docker ran with %q, want %q", line, want)
				}
			}
		})
	}
}

// pingSocket is an engine that only answers GET /_ping.
func pingSocket(t *testing.T) string {
	t.Helper()
	// t.TempDir is too long for a unix socket on some systems.
	dir, err := os.MkdirTemp("", "rp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "unix://" + path
}
