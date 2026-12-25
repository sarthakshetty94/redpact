package docker

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// engineVars are what the Docker CLI picks its engine by.
var engineVars = []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH"}

// environ is base with the docker command aimed at h. An unknown engine,
// the zero Host, leaves the choice to the command.
func (h Host) environ(base []string) []string {
	if h.Addr == "" {
		return base
	}
	env := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(engineVars, name)
	})
	// The command reads a context's own TLS files and SSH options best.
	if h.Context != "" {
		return append(env, "DOCKER_CONTEXT="+h.Context)
	}
	env = append(env, "DOCKER_HOST="+h.Addr)
	if h.TLS != nil {
		env = append(env, "DOCKER_CERT_PATH="+h.TLS.Dir, "DOCKER_TLS=1")
		if h.TLS.Verify {
			env = append(env, "DOCKER_TLS_VERIFY=1")
		}
	}
	return env
}

// socket is the path a container mounts to reach the engine h itself, as
// the engine's machine names it. On Linux that is the socket h was found
// at. Elsewhere, and under Docker Desktop, Colima and Lima, the engine runs
// in a virtual machine where it listens at the usual path.
func (h Host) socket(goos string) string {
	const usual = "/var/run/docker.sock"
	u, err := url.Parse(h.Addr)
	if err != nil || u.Scheme != "unix" || goos != "linux" {
		return usual
	}
	for _, vm := range []string{"/.docker/desktop/", "/.colima/", "/.lima/"} {
		if strings.Contains(u.Path, vm) {
			return usual
		}
	}
	return filepath.Clean(u.Path)
}

// host is the engine d uses, the zero Host when Engine is not set.
func (d Docker) host(ctx context.Context) (Host, error) {
	if d.Engine == nil {
		return Host{}, nil
	}
	return d.Engine(ctx)
}

// portHost is where the ports of a container d just reached are published.
func (d Docker) portHost(ctx context.Context) (string, error) {
	h, err := d.host(ctx)
	if err != nil {
		return "", err
	}
	host, _ := h.Published()
	return host, nil
}

// Address is the address of the engine d uses, "" when Engine is not set.
func (d Docker) Address(ctx context.Context) (string, error) {
	h, err := d.host(ctx)
	return h.Addr, err
}

func (d Docker) socket(ctx context.Context) (string, error) {
	h, err := d.host(ctx)
	if err != nil {
		return "", err
	}
	return h.socket(runtime.GOOS), nil
}

// command is the docker command on PATH, aimed at d's engine. Every docker
// process that needs an engine is made here.
func (d Docker) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	h, err := d.host(ctx)
	if err != nil {
		return nil, err
	}
	return dockerCommand(ctx, h, args...), nil
}

func dockerCommand(ctx context.Context, h Host, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = h.environ(os.Environ())
	return cmd
}

// output runs docker through Run, or the docker command when it is nil.
func (d Docker) output(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if d.Run != nil {
		return d.Run(ctx, args...)
	}
	cmd, err := d.command(ctx, args...)
	if err != nil {
		return nil, nil, err
	}
	return capture(cmd)
}

func capture(cmd *exec.Cmd) ([]byte, []byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}
