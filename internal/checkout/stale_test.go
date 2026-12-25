package checkout

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

// reposGit holds several repositories, by main worktree, and records which
// folders were read.
type reposGit struct {
	fakeGit
	trees map[string][]string
	bases map[string]string

	mu      sync.Mutex
	sources []string
	lists   []string
}

func (g *reposGit) Checkout(_ context.Context, dir string) (string, string, error) {
	for repo, dirs := range g.trees {
		if slices.Contains(dirs, dir) {
			return repo, "b" + dir, nil
		}
	}
	return "", "", errors.New("no repository at " + dir)
}

func (g *reposGit) Base(_ context.Context, repo string) (string, error) {
	return g.bases[repo], nil
}

func (g *reposGit) Worktrees(_ context.Context, repo string) ([]git.Worktree, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lists = append(g.lists, repo)
	var out []git.Worktree
	for _, dir := range g.trees[repo] {
		out = append(out, git.Worktree{Path: dir, Branch: "b" + dir})
	}
	return out, nil
}

func (g *reposGit) Source(_ context.Context, dir string) (evidence.SourceState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sources = append(g.sources, dir)
	return evidence.SourceState{Commit: "c1"}, nil
}

// took returns the worktrees whose code and the repositories whose
// worktrees were read since it was last asked.
func (g *reposGit) took() (sources, lists []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	sources, lists = g.sources, g.lists
	g.sources, g.lists = nil, nil
	slices.Sort(sources)
	slices.Sort(lists)
	return sources, lists
}

// twoRepos is a registry that keeps reads, with runs in /r1/a, /r1/b and
// /r2/a.
func twoRepos(t *testing.T) (*Registry, *reposGit) {
	t.Helper()
	g := &reposGit{
		trees: map[string][]string{"/r1": {"/r1", "/r1/a", "/r1/b"}, "/r2": {"/r2", "/r2/a"}},
		bases: map[string]string{"/r1": "main", "/r2": "main"},
	}
	r := New(g, &fakeStore{}, fakeClock{})
	for _, dir := range []string{"/r1/a", "/r1/b", "/r2/a"} {
		finished := run("r"+dir, evidence.CheckoutID(dir), dir, evidence.StatusFinished, t0)
		finished.Source = &evidence.Source{End: &evidence.SourceState{Commit: "c1"}}
		r.Note(context.Background(), finished)
	}
	r.CacheReads(time.Minute)
	return r, g
}

var heardCases = []struct {
	name  string
	event evidence.Event
	// trees are the worktrees read again, repos the repositories.
	trees, repos []string
}{
	// Nothing Redpact did moved a ref, but the checkout's files may have
	// changed since they were read, and its branch with them.
	{"a run was queued", evidence.Event{Type: evidence.RunQueued, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a"}, []string{"/r1"}},
	{"a run started", evidence.Event{Type: evidence.RunStarted, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a"}, []string{"/r1"}},
	// The commands of a run and an agent may do anything to the repository.
	{"a run finished", evidence.Event{Type: evidence.RunFinished, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	{"an agent finished", evidence.Event{Type: evidence.AgentFinished, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	// A merge moves the base branch, and says so with both events.
	{"a report changed", evidence.Event{Type: evidence.ReportUpdated, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	{"a delivery changed", evidence.Event{Type: evidence.MergeState, CheckoutID: evidence.CheckoutID("/r1/a")}, []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	{"a worktree moved a ref", changeEvent(git.StateChange{Repo: "/r1", Worktree: "/r1/a"}, t0), []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	{"a shared ref moved", changeEvent(git.StateChange{Repo: "/r1"}, t0), []string{"/r1/a", "/r1/b"}, []string{"/r1"}},
	{"another repository changed", changeEvent(git.StateChange{Repo: "/r2"}, t0), []string{"/r2/a"}, []string{"/r2"}},
	// Without a known repository, everything may be old.
	{"a change names nothing", evidence.Event{Type: evidence.CheckoutChanged}, []string{"/r1/a", "/r1/b", "/r2/a"}, []string{"/r1", "/r2"}},
	{"a run names an unknown checkout", evidence.Event{Type: evidence.RunQueued, CheckoutID: "ffffffffffff"}, []string{"/r1/a", "/r1/b", "/r2/a"}, []string{"/r1", "/r2"}},
	{"a log line", evidence.Event{Type: evidence.TestLog, CheckoutID: evidence.CheckoutID("/r1/a")}, nil, nil},
	{"agent output", evidence.Event{Type: evidence.AgentOutput, CheckoutID: evidence.CheckoutID("/r1/a")}, nil, nil},
}

// An event makes lists read again what it may have changed and nothing of
// other repositories.
func TestHeardRereadsWhatMayHaveChanged(t *testing.T) {
	for _, tc := range heardCases {
		t.Run(tc.name, func(t *testing.T) {
			r, g := twoRepos(t)
			r.List()
			g.took()
			r.Heard(tc.event)
			r.List()
			if trees, repos := g.took(); !slices.Equal(trees, tc.trees) || !slices.Equal(repos, tc.repos) {
				t.Fatalf("read worktrees %v of repositories %v again, want %v of %v", trees, repos, tc.trees, tc.repos)
			}
		})
	}
}

// Boards follow the same events: what History and the inbox show is as old
// as what List says.
func TestBoardsRereadWhatMayHaveChanged(t *testing.T) {
	for _, tc := range heardCases {
		t.Run(tc.name, func(t *testing.T) {
			r, g := twoRepos(t)
			// The main worktrees are on the base, so only runs' are on boards.
			g.trees = map[string][]string{"/r1": {"/r1/a", "/r1/b"}, "/r2": {"/r2/a"}}
			var mu sync.Mutex
			var logs []string
			board := &fakeBoardGit{bases: g.bases, onLog: func(dir string) {
				mu.Lock()
				defer mu.Unlock()
				logs = append(logs, dir)
			}}
			s := NewService(board, fakeFiles{}, r)
			s.CacheBoard(time.Minute)
			read := func() {
				for _, repo := range []string{"/r1", "/r2"} {
					if _, err := s.Work(t.Context(), evidence.RepoID(repo)); err != nil {
						t.Fatal(err)
					}
				}
			}
			read()
			logs = nil
			s.Heard(tc.event)
			read()
			slices.Sort(logs)
			if !slices.Equal(logs, tc.trees) {
				t.Fatalf("read %v again, want %v", logs, tc.trees)
			}
		})
	}
}

// A worktree whose repository cannot be told, here because git lists it for
// two, is read again after every change.
func TestHeardRereadsWorktreesOfUnclearRepositories(t *testing.T) {
	r, g := twoRepos(t)
	g.trees["/r2"] = append(g.trees["/r2"], "/r1/b")
	r.List()
	g.took()
	r.Heard(changeEvent(git.StateChange{Repo: "/r2"}, t0))
	r.List()
	if trees, _ := g.took(); !slices.Equal(trees, []string{"/r1/b", "/r2/a"}) {
		t.Fatalf("read %v again, want /r1/b too", trees)
	}
}

// A base branch a person picks shows in the next list, without waiting for
// an event, and leaves other repositories' reads alone.
func TestSetBaseShowsInList(t *testing.T) {
	r, g := twoRepos(t)
	s := NewService(&fakeBoardGit{bases: g.bases}, fakeFiles{}, r)
	s.Bases = &fakeBases{board: &fakeBoardGit{bases: g.bases}, chosen: map[string]string{}, branches: []string{"develop", "main"}}
	base := func() string {
		t.Helper()
		// No run named the main worktree, so its base is read from git.
		for _, c := range r.List() {
			if c.Path == "/r1" && c.Base != nil {
				return *c.Base
			}
		}
		t.Fatal("the main worktree is not listed with a base")
		return ""
	}
	if got := base(); got != "main" {
		t.Fatalf("base = %q before the change, want main", got)
	}
	g.took()
	if _, err := s.SetBase(t.Context(), evidence.RepoID("/r1"), "develop"); err != nil {
		t.Fatal(err)
	}
	if got := base(); got != "develop" {
		t.Fatalf("base = %q after picking develop", got)
	}
	if _, repos := g.took(); !slices.Equal(repos, []string{"/r1"}) {
		t.Fatalf("read repositories %v again, want only /r1", repos)
	}
}
