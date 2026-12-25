// Package docker finds and talks to the Docker engine through the docker
// command: it starts and removes the containers of a test's services and
// workspaces, and reads services from a Compose file through
// `docker compose config`, which resolves interpolation, extends and
// relative paths the way Compose itself does. It names what Redpact creates
// on the engine and the labels it finds them by again.
package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env is what host discovery reads from the machine. FromOS fills it in;
// tests pass their own.
type Env struct {
	Getenv   func(string) string
	Home     string // empty skips the sockets under the home folder
	UID      int    // negative skips the /run/user sockets
	ReadFile func(string) ([]byte, error)
}

// FromOS reads the environment, home folder and files of this process.
func FromOS() Env {
	home, _ := os.UserHomeDir()
	return Env{Getenv: os.Getenv, Home: home, UID: os.Getuid(), ReadFile: os.ReadFile}
}

// TLS names the folder holding ca.pem, cert.pem and key.pem, as the Docker
// CLI's DOCKER_CERT_PATH and the folder of a context's certificates do.
type TLS struct {
	Dir    string
	Verify bool
}

// Candidate is one place a Docker engine may listen. Problem is set when the
// place could not be worked out, for example a context with no metadata.
type Candidate struct {
	Source string
	// Context is the docker context that names the host, if one does.
	Context string
	Host    string
	TLS     *TLS
	Problem string
}

// Host is the Docker engine Find picked.
type Host struct {
	Source  string
	Context string // the docker context that names Addr, if one does
	Addr    string // unix:///path, tcp://host:port or ssh://host
	TLS     *TLS
}

// PortHost is where published container ports are reached: the engine's
// host for a TCP engine, localhost for a local socket.
func (h Host) PortHost() string {
	u, err := url.Parse(h.Addr)
	if err != nil || u.Scheme != "tcp" || u.Hostname() == "" {
		return "localhost"
	}
	return u.Hostname()
}

// Published says where published ports are reached and the IP to publish
// them on. A local engine publishes on 127.0.0.1 only, so ports are
// reached at that address; a remote one publishes on every address,
// reached at its host.
func (h Host) Published() (portHost, publishIP string) {
	host := h.PortHost()
	if host == "localhost" {
		return "127.0.0.1", "127.0.0.1"
	}
	return host, ""
}

// Candidates lists the places to look for a Docker engine, in the order the
// Docker CLI and testcontainers use: DOCKER_HOST, the current docker context,
// then the well-known sockets of Docker, rootless Docker and Podman.
func Candidates(env Env) []Candidate {
	var out []Candidate
	seen := map[string]bool{}
	add := func(c Candidate) {
		if c.Problem == "" && seen[c.Host] {
			return
		}
		seen[c.Host] = true
		out = append(out, c)
	}

	if h := env.Getenv("DOCKER_HOST"); h != "" {
		add(Candidate{Source: "DOCKER_HOST", Host: h, TLS: tlsFromEnv(env, h)})
	}
	if c, ok := fromContext(env, configDir(env)); ok {
		add(c)
	}

	sock := func(source string, parts ...string) {
		add(Candidate{Source: source, Host: "unix://" + filepath.Join(parts...)})
	}
	runtime := env.Getenv("XDG_RUNTIME_DIR")
	sock("default socket", "/var/run/docker.sock")
	if runtime != "" {
		sock("rootless Docker", runtime, "docker.sock")
	}
	if env.Home != "" {
		sock("Docker Desktop", env.Home, ".docker/run/docker.sock")
		sock("Docker Desktop", env.Home, ".docker/desktop/docker.sock")
	}
	userRun := ""
	if env.UID >= 0 {
		userRun = filepath.Join("/run/user", strconv.Itoa(env.UID))
		sock("rootless Docker", userRun, "docker.sock")
	}
	if runtime != "" {
		sock("Podman", runtime, "podman/podman.sock")
	}
	if userRun != "" {
		sock("Podman", userRun, "podman/podman.sock")
	}
	sock("Podman", "/run/podman/podman.sock")
	return out
}

func configDir(env Env) string {
	if dir := env.Getenv("DOCKER_CONFIG"); dir != "" || env.Home == "" {
		return dir
	}
	return filepath.Join(env.Home, ".docker")
}

// tlsFromEnv follows the Docker CLI: DOCKER_TLS or DOCKER_TLS_VERIFY turns
// TLS on for a TCP host, only DOCKER_TLS_VERIFY checks the server's
// certificate, and DOCKER_CERT_PATH alone does neither.
func tlsFromEnv(env Env, host string) *TLS {
	verify := env.Getenv("DOCKER_TLS_VERIFY") != ""
	if (!verify && env.Getenv("DOCKER_TLS") == "") || !strings.HasPrefix(host, "tcp://") {
		return nil
	}
	dir := env.Getenv("DOCKER_CERT_PATH")
	if dir == "" {
		dir = configDir(env)
	}
	return &TLS{Dir: dir, Verify: verify}
}

// fromContext reads the current docker context: DOCKER_CONTEXT, else
// currentContext in config.json. The default context adds nothing, since its
// socket is checked anyway.
func fromContext(env Env, configDir string) (Candidate, bool) {
	if configDir == "" {
		return Candidate{}, false
	}
	name := env.Getenv("DOCKER_CONTEXT")
	if name == "" {
		path := filepath.Join(configDir, "config.json")
		var cfg struct {
			CurrentContext string `json:"currentContext"`
		}
		if err := readJSON(env, path, &cfg); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return Candidate{}, false
			}
			return Candidate{Source: "docker config", Problem: fmt.Sprintf("cannot read %s: %v", path, err)}, true
		}
		name = cfg.CurrentContext
	}
	if name == "" || name == "default" {
		return Candidate{}, false
	}

	source := fmt.Sprintf("context %q", name)
	sum := sha256.Sum256([]byte(name))
	id := hex.EncodeToString(sum[:])
	path := filepath.Join(configDir, "contexts", "meta", id, "meta.json")
	var meta struct {
		Endpoints struct {
			Docker struct {
				Host          string `json:"Host"`
				SkipTLSVerify bool   `json:"SkipTLSVerify"`
			} `json:"docker"`
		} `json:"Endpoints"`
	}
	if err := readJSON(env, path, &meta); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Candidate{Source: source, Problem: "no metadata for this context"}, true
		}
		return Candidate{Source: source, Problem: fmt.Sprintf("cannot read %s: %v", path, err)}, true
	}
	if meta.Endpoints.Docker.Host == "" {
		return Candidate{Source: source, Problem: "this context has no Docker endpoint"}, true
	}
	c := Candidate{Source: source, Context: name, Host: meta.Endpoints.Docker.Host}
	skip := meta.Endpoints.Docker.SkipTLSVerify
	certs := filepath.Join(configDir, "contexts", "tls", id, "docker")
	if strings.HasPrefix(c.Host, "tcp://") && (skip || hasCerts(env, certs)) {
		c.TLS = &TLS{Dir: certs, Verify: !skip}
	}
	return c, true
}

// hasCerts reports whether dir holds any file that makes a context use TLS.
func hasCerts(env Env, dir string) bool {
	return slices.ContainsFunc([]string{"ca.pem", "cert.pem", "key.pem"}, func(name string) bool {
		_, err := env.ReadFile(filepath.Join(dir, name))
		return err == nil
	})
}

func readJSON(env Env, path string, v any) error {
	data, err := env.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// places are the candidates Find tries.
func places(env Env, override string) []Candidate {
	if override != "" {
		return []Candidate{{Source: "setting docker.host", Host: override, TLS: tlsFromEnv(env, override)}}
	}
	return Candidates(env)
}

func (c Candidate) host() Host {
	return Host{Source: c.Source, Context: c.Context, Addr: c.Host, TLS: c.TLS}
}

// Attempt is one candidate Find tried and why it was passed over.
type Attempt struct {
	Source string
	Host   string
	Err    string
}

// UnavailableError lists every place Find looked, so the user sees why each
// one failed.
type UnavailableError struct {
	Attempts []Attempt
}

func (e *UnavailableError) Error() string {
	var b strings.Builder
	b.WriteString("no Docker host answered:")
	for _, a := range e.Attempts {
		b.WriteString("\n  " + a.Source)
		if a.Host != "" {
			b.WriteString(" (" + a.Host + ")")
		}
		b.WriteString(": " + a.Err)
	}
	return b.String()
}

// pingTimeout bounds each candidate, so a dead TCP host does not hold up the
// sockets after it.
const pingTimeout = 3 * time.Second

// Find returns the first candidate whose engine answers ping. A non-empty
// override, from Redpact's settings, is the only host tried; like one given
// to the Docker CLI, it takes its TLS from the environment.
func Find(ctx context.Context, env Env, override string, ping func(context.Context, Host) error) (Host, error) {
	var tried []Attempt
	for _, c := range places(env, override) {
		if c.Problem != "" {
			tried = append(tried, Attempt{Source: c.Source, Err: c.Problem})
			continue
		}
		h := c.host()
		pctx, cancel := context.WithTimeout(ctx, pingTimeout)
		err := ping(pctx, h)
		cancel()
		if err == nil {
			return h, nil
		}
		tried = append(tried, Attempt{Source: c.Source, Host: c.Host, Err: err.Error()})
		if ctx.Err() != nil {
			break
		}
	}
	return Host{}, &UnavailableError{Attempts: tried}
}
