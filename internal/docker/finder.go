package docker

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Finder remembers the engine it found, so later calls only check that it
// still answers. A process shares one, so what doctor names, what docker
// commands use and where ports are reached are the same engine. When it stops, Finder looks again, which catches an engine
// that was started, stopped or switched while the runtime ran.
type Finder struct {
	Env      Env
	Override string
	Ping     func(context.Context, Host) error
	// Err, when set, is returned by every lookup: the settings that may
	// name the host could not be read. It does not stop the runtime,
	// since tests run without Docker.
	Err error

	mu   sync.Mutex
	last *Host
	// asked is when last was last asked.
	asked time.Time
}

// NewFinder looks for Docker on this machine the way the Docker CLI does,
// unless override names a host.
func NewFinder(override string) *Finder {
	return &Finder{Env: FromOS(), Override: override, Ping: Ping}
}

// trusted is how long an engine that answered is used without asking again,
// so a run's many docker commands do not each pay for a ping.
const trusted = 5 * time.Second

// Host returns an engine that answers ping, or an *UnavailableError.
func (f *Finder) Host(ctx context.Context) (Host, error) {
	return f.find(ctx, false)
}

// Engine is Host for a docker command about to run. An engine that is only
// slow to answer is kept: its containers are on it, and another engine
// that answers does not have them.
func (f *Finder) Engine(ctx context.Context) (Host, error) {
	return f.find(ctx, true)
}

func (f *Finder) find(ctx context.Context, keep bool) (Host, error) {
	if f.Err != nil {
		return Host{}, f.Err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.last != nil {
		if keep && time.Since(f.asked) < trusted {
			return *f.last, nil
		}
		pctx, cancel := context.WithTimeout(ctx, pingTimeout)
		err := f.Ping(pctx, *f.last)
		cancel()
		if ctx.Err() != nil {
			// The caller gave up, which says nothing about the engine.
			return Host{}, ctx.Err()
		}
		if err == nil || (keep && errors.Is(err, context.DeadlineExceeded)) {
			f.asked = time.Now()
			return *f.last, nil
		}
		f.last = nil
	}
	h, err := Find(ctx, f.Env, f.Override, f.Ping)
	if err != nil {
		return Host{}, err
	}
	f.last, f.asked = &h, time.Now()
	return h, nil
}

// Configured is the engine the settings name, whether or not it answers;
// the zero Host when they name none.
func (f *Finder) Configured() Host {
	if f.Override == "" {
		return Host{}
	}
	return places(f.Env, f.Override)[0].host()
}

// PortHost is where the engine's published ports are reached. It looks for
// the engine only when the places it may be found at differ in that, and
// goes by the first of them when none answers.
func (f *Finder) PortHost(ctx context.Context) string {
	var first string
	for _, c := range places(f.Env, f.Override) {
		if c.Problem != "" {
			continue
		}
		host, _ := c.host().Published()
		if first == "" {
			first = host
		}
		if host == first {
			continue
		}
		if h, err := f.Engine(ctx); err == nil {
			first, _ = h.Published()
		}
		break
	}
	return first
}

// Addr is the address of the engine Host finds.
func (f *Finder) Addr(ctx context.Context) (string, error) {
	h, err := f.Host(ctx)
	if err != nil {
		return "", err
	}
	return h.Addr, nil
}
