package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/docker"
	"github.com/wo658/redpact/internal/evidence"
)

// WorktreeApps runs a repository's app in a container from the files a
// worktree holds now, committed or not, for a person to try the change.
// Starting it again takes the files as they are then. The container belongs
// to the worktree's session and lives as its services do: they start and
// stop together, and whatever removes a service removes the app. The sweep
// stops both once unused and removes them with the worktree.
//
// A start holds the app's lock throughout and the session's lock only while
// the services start, so a run need not wait for a build. A run takes the
// session's lock alone, and a stop never waits for it.
type WorktreeApps struct {
	// Apps launches the container, as it does for a base branch.
	Apps *BaseApps
	// Lock holds a checkout's session, whose services the app shares,
	// while they start.
	Lock func(checkout string) (func(), error)
	Uses WorkspaceUses
	// Services are the session's, which stop with the app.
	Services SessionServices
	// Sources tells what code a worktree holds, and Git what is committed.
	Sources AppSources
	Git     AppGit

	mu    sync.Mutex
	tries map[string]*appTry
	// started ends the record of the services each checkout's app started.
	started map[string][]func()
	// stopped are the checkouts whose app a person stopped last, so a
	// commit looked at meanwhile does not start it again.
	stopped map[string]bool
	// seen is the last commit of a checkout that was built or decided not
	// to need a build.
	seen map[string]string
}

// AppSources reads the code a worktree holds; *checkout.Registry is one.
type AppSources interface {
	// Source may answer with what was read a moment ago, so it can be
	// asked for on every request.
	Source(ctx context.Context, root string) (evidence.SourceState, error)
	// SourceNow reads the worktree afresh.
	SourceNow(ctx context.Context, root string) (evidence.SourceState, error)
}

// AppGit names Git objects; git.CLI is one.
type AppGit interface {
	Resolve(ctx context.Context, dir, rev string) (string, error)
}

var errServicesGone = errors.New("the services the app uses were removed while it started")

// appTry is an app being started, or the last start that failed. A
// running app is known by its container alone, so it outlives the runtime.
type appTry struct {
	state  checkout.BaseAppState
	detail string
	cancel context.CancelFunc
	// root is the worktree, and source the code it is built from, empty
	// until that is read.
	root   string
	source evidence.SourceState
	// again: a commit came while the app was being built.
	again bool
}

// settings reads the settings of the worktree at root.
func (s *WorktreeApps) settings(ctx context.Context, root string) (config.Settings, error) {
	return s.Apps.readAppSettings(root, "", func() (string, error) { return s.Apps.repoOf(ctx, root) })
}

// Get returns the app of the worktree at root.
func (s *WorktreeApps) Get(ctx context.Context, root string) (checkout.WorktreeApp, error) {
	out := checkout.WorktreeApp{State: checkout.BaseAppStateStopped}
	settings, err := s.settings(ctx, root)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Declared = settings.App != nil && settings.Workspace != nil
	id := evidence.CheckoutID(root)
	s.mu.Lock()
	if try := s.tries[id]; try != nil {
		out.State, out.Detail = try.state, try.detail
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	if !out.Declared {
		return out, nil
	}
	found, err := s.Apps.Engine.Containers(ctx, s.marks(id))
	if err != nil {
		return out, err
	}
	for _, c := range found {
		if c.State != "running" || c.Ports[BaseAppPort] == 0 {
			continue
		}
		// Its log can show local values, so there is none without them.
		locals, err := s.localsOf(ctx, root)
		if err != nil {
			return out, err
		}
		log, exited, err := s.Apps.exited(ctx, c.ID, locals)
		if err != nil {
			return out, err
		}
		if exited {
			out.State, out.Detail = checkout.BaseAppStateFailed, "the app exited:\n"+log
			return out, nil
		}
		out.State, out.URL = checkout.BaseAppStateRunning, "http://"+appTarget(c)
		if !c.CreatedAt.IsZero() {
			out.StartedAt = &c.CreatedAt
		}
		out.SourceChanged = s.changed(ctx, root, c.Labels[docker.LabelTree])
	}
	return out, nil
}

// changed reports whether the worktree holds other code than tree. A tree or
// code that is not known is no change.
func (s *WorktreeApps) changed(ctx context.Context, root, tree string) bool {
	if tree == "" {
		return false
	}
	now, err := s.Sources.Source(ctx, root)
	return err == nil && now.Tree != "" && now.Tree != tree
}

func (s *WorktreeApps) localsOf(ctx context.Context, root string) (map[string]string, error) {
	repo, err := s.Apps.repoOf(ctx, root)
	if err != nil {
		return nil, err
	}
	return s.Apps.localsOf(ctx, repo)
}

// Start runs the app from the worktree's files as they are now, in place
// of one that runs, and returns while it is being built.
func (s *WorktreeApps) Start(ctx context.Context, root string) (checkout.WorktreeApp, error) {
	id := evidence.CheckoutID(root)
	repo, err := s.Apps.repoOf(ctx, root)
	if err != nil {
		return checkout.WorktreeApp{}, err
	}
	s.mu.Lock()
	delete(s.stopped, id)
	s.mu.Unlock()
	s.start(ctx, id, root, repo)
	return s.Get(ctx, root)
}

// start builds the app unless it is being built or a person stopped it.
func (s *WorktreeApps) start(ctx context.Context, id, root, repo string) {
	s.mu.Lock()
	if try := s.tries[id]; s.stopped[id] || try != nil && try.state == checkout.BaseAppStateStarting {
		s.mu.Unlock()
		return
	}
	tctx, cancel := context.WithCancel(s.Apps.lifetime(ctx))
	try := &appTry{state: checkout.BaseAppStateStarting, cancel: cancel, root: root}
	if s.tries == nil {
		s.tries = map[string]*appTry{}
	}
	s.tries[id] = try
	s.mu.Unlock()
	s.publish(ctx, root)

	run := func() {
		s.run(tctx, try, id, root, repo)
		s.mu.Lock()
		again := try.again
		s.mu.Unlock()
		if again {
			s.committed(s.Apps.lifetime(ctx), id)
		}
	}
	if s.Apps.Go != nil {
		s.Apps.Go(run)
	} else {
		go run()
	}
}

// Stop stops the app of the worktree at root and then the session's
// services, which keep their data. Services a run uses stay up: the app is
// stopped all the same and a SessionError says so.
func (s *WorktreeApps) Stop(ctx context.Context, root string) (checkout.WorktreeApp, error) {
	id := evidence.CheckoutID(root)
	s.mu.Lock()
	if try := s.tries[id]; try != nil {
		try.cancel()
		delete(s.tries, id)
	}
	if s.stopped == nil {
		s.stopped = map[string]bool{}
	}
	s.stopped[id] = true
	s.mu.Unlock()
	// The canceled start may still hold the session or be making the
	// container, so it ends first.
	lock := s.Apps.lock("app-" + id)
	for !lock.TryLock() {
		s.mu.Lock()
		again := s.tries[id] != nil
		s.mu.Unlock()
		if again {
			// Someone asked for a start since, which replaces the old app.
			return s.Get(ctx, root)
		}
		time.Sleep(stopPoll)
	}
	err := s.takeDown(ctx, id, root)
	lock.Unlock()
	s.publish(ctx, root)
	if err != nil {
		return checkout.WorktreeApp{}, fmt.Errorf("stop the services: %w", err)
	}
	return s.Get(ctx, root)
}

// stopPoll paces a stop that waits for the start it canceled.
const stopPoll = 10 * time.Millisecond

// takeDown removes the app's container and stops the session's services;
// the app's lock is held.
func (s *WorktreeApps) takeDown(ctx context.Context, id, root string) error {
	s.Apps.remove(ctx, s.marks(id))
	s.mu.Lock()
	started := s.started[id]
	delete(s.started, id)
	s.mu.Unlock()
	for _, stop := range started {
		stop()
	}
	_, err := s.Services.Stop(ctx, root)
	return err
}

// lockSession waits for the session's lock until ctx ends. The lock itself
// cannot be given up on, so one that comes too late is released at once.
func (s *WorktreeApps) lockSession(ctx context.Context, id string) (func(), error) {
	type result struct {
		unlock func()
		err    error
	}
	got := make(chan result)
	go func() {
		unlock, err := s.Lock(id)
		select {
		case got <- result{unlock, err}:
		case <-ctx.Done():
			if err == nil {
				unlock()
			}
		}
	}()
	select {
	case r := <-got:
		return r.unlock, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// startServices starts what the app uses in the session and returns the IDs
// of the session's service containers with it.
func (s *WorktreeApps) startServices(ctx context.Context, id, root string, req ServiceRequest) (Started, func(), []string, error) {
	unlock, err := s.lockSession(ctx, id)
	if err != nil {
		return Started{}, nil, nil, fmt.Errorf("the worktree's session: %w", err)
	}
	defer unlock()
	req.Keep = true
	started, stop, err := s.Apps.Deps.Start(ctx, req)
	if err != nil {
		return Started{}, nil, nil, err
	}
	s.mu.Lock()
	if s.started == nil {
		s.started = map[string][]func(){}
	}
	s.started[id] = append(s.started[id], stop)
	s.mu.Unlock()
	// Waiting for a run may have used up the session's idle time.
	s.touch(id)
	ids, err := s.serviceIDs(ctx, root)
	return started, stop, ids, err
}

func (s *WorktreeApps) serviceIDs(ctx context.Context, root string) ([]string, error) {
	items, err := s.Services.containers(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("list the session's services: %w", err)
	}
	ids := make([]string, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// checkServices fails when one of the services in ids is gone. A run may
// remove them once the session is unlocked, before the app has a container
// that would be removed with them.
func (s *WorktreeApps) checkServices(ctx context.Context, root string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	now, err := s.serviceIDs(ctx, root)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.Contains(now, id) {
			return errServicesGone
		}
	}
	return nil
}

// marks tell a worktree's app from every other container.
func (s *WorktreeApps) marks(id string) map[string]string {
	return map[string]string{docker.LabelHome: s.Apps.Home, docker.LabelKind: docker.KindApp, docker.LabelCheckout: id}
}

func (s *WorktreeApps) run(ctx context.Context, try *appTry, id, root, repo string) {
	defer try.cancel()
	// A start asked for right after a stop waits until the stopped one has
	// removed what it made; both use one container name.
	lock := s.Apps.lock("app-" + id)
	lock.Lock()
	defer lock.Unlock()
	if ctx.Err() != nil {
		return
	}
	// The sweep must not take the app for one left unused.
	s.touch(id)
	var services []string
	labels := map[string]string{docker.LabelWorktree: root, docker.LabelKeep: string(config.KeepSession)}
	maps.Copy(labels, s.sourceLabels(ctx, try, id))
	_, stop, err := s.Apps.launch(ctx, appLaunch{
		dir: root, source: repo, repo: evidence.RepoID(repo),
		name: docker.AppContainer(s.Apps.Home, id), kind: docker.KindApp, marks: s.marks(id),
		labels: labels,
		services: func(ctx context.Context, req ServiceRequest) (started Started, stop func(), err error) {
			started, stop, services, err = s.startServices(ctx, id, root, req)
			return started, stop, err
		},
	})
	// Services that went explain a build that broke better than its log.
	if gone := s.checkServices(ctx, root, services); err == nil || errors.Is(gone, errServicesGone) {
		err = gone
	}
	if err != nil && ctx.Err() == nil {
		// Its services do not stay up without it.
		var refused *SessionError
		if err := s.takeDown(ctx, id, root); err != nil && (!errors.As(err, &refused) || refused.Code != SessionBusy) {
			s.Apps.logf("services of the app of %s: %v", root, err)
		}
	}
	s.touch(id)
	s.mu.Lock()
	current := s.tries[id] == try
	switch {
	case !current:
	case err != nil:
		try.state, try.detail = checkout.BaseAppStateFailed, err.Error()
	default:
		delete(s.tries, id)
	}
	s.mu.Unlock()
	if !current && stop != nil {
		stop()
	}
	if err != nil && current {
		s.Apps.logf("app of %s: %v", root, err)
	}
	s.publish(ctx, root)
}

// sourceLabels reads the code try is built from, for its container. It is
// called before launch reads any file, so an edit made during the build shows
// as a change rather than as what runs. Without an answer the app runs all
// the same and is never said to have changed.
func (s *WorktreeApps) sourceLabels(ctx context.Context, try *appTry, id string) map[string]string {
	source, err := s.Sources.SourceNow(ctx, try.root)
	if err != nil {
		s.Apps.logf("app of %s: cannot read its source: %v", try.root, err)
		return nil
	}
	if source.Tree == "" {
		return nil
	}
	s.mu.Lock()
	try.source = source
	s.see(id, source.Commit)
	s.mu.Unlock()
	return map[string]string{docker.LabelCommit: source.Commit, docker.LabelTree: source.Tree}
}

// see records a commit as decided on; s.mu is held.
func (s *WorktreeApps) see(id, commit string) {
	if s.seen == nil {
		s.seen = map[string]string{}
	}
	s.seen[id] = commit
}

// FollowCommits rebuilds running apps whose settings ask for it when a
// commit changes their code, until ctx ends. The bus tells of commits; the
// apps are gone through once at the start, and again if the bus dropped this
// subscriber, for the commits it did not tell of.
func (s *WorktreeApps) FollowCommits(ctx context.Context, bus *checkout.Bus) {
	for ctx.Err() == nil {
		_, events, cancel := bus.Subscribe(0, false, "")
		s.catchUp(ctx)
		s.follow(ctx, events)
		cancel()
	}
}

// follow handles events until ctx ends or they do. Reading a worktree can
// take long, so it never holds up the events behind it.
func (s *WorktreeApps) follow(ctx context.Context, events <-chan checkout.Entry) {
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				return
			}
			if e.Event.Type == evidence.CheckoutChanged && e.Event.CheckoutID != "" {
				go s.committed(ctx, e.Event.CheckoutID)
			}
		}
	}
}

func (s *WorktreeApps) catchUp(ctx context.Context) {
	found, err := s.Apps.Engine.Containers(ctx, map[string]string{docker.LabelHome: s.Apps.Home, docker.LabelKind: docker.KindApp})
	if err != nil {
		// The next commit asks again.
		return
	}
	for _, c := range found {
		go s.committed(ctx, c.Labels[docker.LabelCheckout])
	}
}

// committed rebuilds the app of the checkout id if its HEAD moved to code the
// app was not built from. It is also told of changes that are no commit, such
// as staged files. An app that is stopped stays so; during a build it is
// called once more when that ends.
func (s *WorktreeApps) committed(ctx context.Context, id string) {
	s.mu.Lock()
	try := s.tries[id]
	if try != nil && try.state == checkout.BaseAppStateStarting {
		try.again = true
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	root, built, err := s.built(ctx, id, try)
	if err != nil || root == "" || built.Tree == "" {
		return
	}
	settings, err := s.settings(ctx, root)
	if err != nil || settings.App == nil || settings.Workspace == nil || !settings.App.RebuildOnCommit {
		return
	}
	now, err := s.Sources.Source(ctx, root)
	if err != nil {
		return
	}
	s.mu.Lock()
	last, ok := s.seen[id]
	if !ok {
		last = built.Commit
	}
	s.mu.Unlock()
	if now.Commit == last {
		return
	}
	// The files may have been edited since the commit, so its own tree
	// tells whether it only committed what the app was built from.
	head, err := s.Git.Resolve(ctx, root, "HEAD^{tree}")
	if err != nil {
		return
	}
	repo, err := s.Apps.repoOf(ctx, root)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.see(id, now.Commit)
	s.mu.Unlock()
	if head == built.Tree || now.Tree == built.Tree {
		return
	}
	s.start(ctx, id, root, repo)
}

// built returns the worktree and the code of the app of the checkout id: of
// failed, its last try, or else of its running container. root is empty when
// there is neither.
func (s *WorktreeApps) built(ctx context.Context, id string, failed *appTry) (root string, source evidence.SourceState, err error) {
	if failed != nil {
		return failed.root, failed.source, nil
	}
	found, err := s.Apps.Engine.Containers(ctx, s.marks(id))
	if err != nil {
		return "", evidence.SourceState{}, err
	}
	for _, c := range found {
		if c.State == "running" && c.Ports[BaseAppPort] != 0 {
			return c.Labels[docker.LabelWorktree], evidence.SourceState{Commit: c.Labels[docker.LabelCommit], Tree: c.Labels[docker.LabelTree]}, nil
		}
	}
	return "", evidence.SourceState{}, nil
}

// touch records a use; best effort, since one not recorded only stops the
// app sooner.
func (s *WorktreeApps) touch(id string) {
	_ = s.Uses.Touch(id)
}

func (s *WorktreeApps) publish(ctx context.Context, root string) {
	deps, _ := s.Apps.Deps.AppDeps(ctx, root)
	s.Apps.publish(deps.Project)
}
