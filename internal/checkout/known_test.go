package checkout

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

func (f fakeCheckouts) Known() []evidence.Checkout { return f }

// everyReadGit counts every read a registry makes. A worktree's repository is
// its parent folder; one under /gone cannot be read.
type everyReadGit struct{ calls atomic.Int32 }

func (g *everyReadGit) Checkout(_ context.Context, dir string) (string, string, error) {
	g.calls.Add(1)
	repo := filepath.Dir(dir)
	if repo == "/gone" {
		return "", "", errors.New("not a git repository")
	}
	return repo, filepath.Base(dir), nil
}

func (g *everyReadGit) Base(context.Context, string) (string, error) {
	g.calls.Add(1)
	return "main", nil
}

func (g *everyReadGit) Divergence(context.Context, string, string) (int, int, error) {
	g.calls.Add(1)
	return 1, 0, nil
}

func (g *everyReadGit) Source(context.Context, string) (evidence.SourceState, error) {
	g.calls.Add(1)
	return evidence.SourceState{Commit: "c1"}, nil
}

func (g *everyReadGit) Resolve(context.Context, string, string) (string, error) {
	g.calls.Add(1)
	return "b1", nil
}

func (g *everyReadGit) Worktrees(context.Context, string) ([]git.Worktree, error) {
	g.calls.Add(1)
	return nil, nil
}

func (g *everyReadGit) Root(_ context.Context, dir string) (string, error) {
	g.calls.Add(1)
	return dir, nil
}

// testedRegistry knows the worktrees at paths, each from a full run a minute
// after the one before it, with its git count at zero.
func testedRegistry(paths ...string) (*Registry, *everyReadGit) {
	fg := &everyReadGit{}
	r := New(fg, &fakeStore{}, fakeClock{})
	for i, p := range paths {
		tested := run("r"+strconv.Itoa(i), evidence.CheckoutID(p), p, evidence.StatusFinished, t0.Add(time.Duration(i)*time.Minute))
		tested.Source = &evidence.Source{End: &evidence.SourceState{Commit: "c1"}}
		tested.Base = &evidence.BaseRef{Branch: "main", Commit: "b1"}
		r.Note(context.Background(), tested)
	}
	fg.calls.Store(0)
	return r, fg
}

// A repository is found by its ID without reading its worktrees, however
// many there are, and one without a known checkout is refused.
func TestRepositoryLookupReadsNoWorktree(t *testing.T) {
	ctx := context.Background()
	lookups := map[string]func(s *Service, id string) error{
		"commit changes": func(s *Service, id string) error {
			_, err := s.CommitChanges(ctx, id, sha)
			return err
		},
		"tests": func(s *Service, id string) error {
			_, err := s.Tests(ctx, id)
			return err
		},
	}
	for name, lookup := range lookups {
		for _, n := range []int{6, 24} {
			t.Run(name+" of "+strconv.Itoa(n), func(t *testing.T) {
				paths := []string{"/gone/x"}
				for i := range n {
					paths = append(paths, "/repo/w"+strconv.Itoa(i))
				}
				r, fg := testedRegistry(paths...)
				s := NewService(&fakeBoardGit{}, fakeFiles{}, r)
				if err := lookup(s, evidence.RepoID("/repo")); err != nil {
					t.Fatal(err)
				}
				// The empty ID is what a checkout without a repository has.
				for _, id := range []string{evidence.RepoID("/other"), ""} {
					if err := lookup(s, id); !errors.Is(err, ErrNotFound) {
						t.Errorf("repository %q: error = %v, want ErrNotFound", id, err)
					}
				}
				if got := fg.calls.Load(); got != 0 {
					t.Errorf("three lookups read git %d times, want 0", got)
				}
			})
		}
	}
}

func TestKnownIsNewestFirstFromMemory(t *testing.T) {
	r, fg := testedRegistry("/b/1", "/a/1", "/c/1", "/b/2")
	var got []string
	for _, c := range r.Known() {
		got = append(got, c.Path)
	}
	if want := []string{"/b/2", "/c/1", "/a/1", "/b/1"}; !slices.Equal(got, want) {
		t.Errorf("Known = %v, want %v", got, want)
	}
	if n := fg.calls.Load(); n != 0 {
		t.Errorf("Known read git %d times, want 0", n)
	}
}
