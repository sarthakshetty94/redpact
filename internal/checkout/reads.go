package checkout

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

// cachedGit answers the reads List repeats for every checkout through
// reads; the rest go to git as they are.
type cachedGit struct {
	Git
	reads *listReads
}

// listReads is what List kept from git, and which repository each worktree
// is of, as git listed them: git answers about a worktree do not say.
type listReads struct {
	*Cache

	mu sync.Mutex
	// trees are the checkouts git listed last, by repository.
	trees map[string]map[string]bool
}

func (l *listReads) listed(repo string, worktrees []git.Worktree) {
	ids := map[string]bool{}
	for _, w := range worktrees {
		ids[evidence.CheckoutID(w.Path)] = true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trees[repo] = ids
}

// reposOf returns the repositories that list a checkout. There can be two
// when a folder was removed and made again for another repository.
func (l *listReads) reposOf(checkout string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var repos []string
	for repo, ids := range l.trees {
		if ids[checkout] {
			repos = append(repos, repo)
		}
	}
	return repos
}

// worktree is the owner of what git says about the worktree at dir.
func (l *listReads) worktree(dir string) owner {
	id := evidence.CheckoutID(dir)
	repos := l.reposOf(id)
	if len(repos) != 1 {
		return owner{checkout: id}
	}
	return owner{repo: repos[0], checkout: id}
}

func shared(repo string) owner {
	return owner{repo: evidence.RepoID(repo)}
}

func key(parts ...string) string {
	return strings.Join(parts, "\x00")
}

func (g cachedGit) Base(ctx context.Context, repo string) (string, error) {
	v, err := g.reads.Do(shared(repo), key("base", repo), func() (any, error) {
		return g.Git.Base(ctx, repo)
	})
	s, _ := v.(string)
	return s, err
}

type divergence struct{ ahead, behind int }

func (g cachedGit) Divergence(ctx context.Context, dir, base string) (int, int, error) {
	v, err := g.reads.Do(g.reads.worktree(dir), key("divergence", dir, base), func() (any, error) {
		ahead, behind, err := g.Git.Divergence(ctx, dir, base)
		return divergence{ahead, behind}, err
	})
	d, _ := v.(divergence)
	return d.ahead, d.behind, err
}

func (g cachedGit) Source(ctx context.Context, dir string) (evidence.SourceState, error) {
	return g.source(ctx, dir, g.reads.Do)
}

// source reads the code of dir through do, which is Do or Redo.
func (g cachedGit) source(ctx context.Context, dir string, do func(owner, string, func() (any, error)) (any, error)) (evidence.SourceState, error) {
	v, err := do(g.reads.worktree(dir), key("source", dir), func() (any, error) {
		return g.Git.Source(ctx, dir)
	})
	s, _ := v.(evidence.SourceState)
	return s, err
}

// Resolve is asked of a repository's main worktree, for its branches.
func (g cachedGit) Resolve(ctx context.Context, repo, rev string) (string, error) {
	v, err := g.reads.Do(shared(repo), key("resolve", repo, rev), func() (any, error) {
		return g.Git.Resolve(ctx, repo, rev)
	})
	s, _ := v.(string)
	return s, err
}

// Worktrees hands each caller its own copy, since the answer is shared.
func (g cachedGit) Worktrees(ctx context.Context, repo string) ([]git.Worktree, error) {
	v, err := g.reads.Do(shared(repo), key("worktrees", repo), func() (any, error) {
		w, err := g.Git.Worktrees(ctx, repo)
		if err == nil {
			g.reads.listed(evidence.RepoID(repo), w)
		}
		return w, err
	})
	w, _ := v.([]git.Worktree)
	return append([]git.Worktree(nil), w...), err
}

// CacheReads makes List reuse what git answered for up to ttl, and share
// reads that overlap. Get, Note and Add still read git afresh: a run, a
// report and a merge are decided on what they return. Call it before the
// registry is used.
func (r *Registry) CacheReads(ttl time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads = &listReads{Cache: NewCache(r.clock.Now, ttl), trees: map[string]map[string]bool{}}
}

// Source returns the code the worktree at root holds, as List reads it: up
// to the cache's time to live old, and without hashing the worktree again.
func (r *Registry) Source(ctx context.Context, root string) (evidence.SourceState, error) {
	return r.listGit().Source(ctx, root)
}

// SourceNow is Source read afresh; the answer replaces the kept one.
func (r *Registry) SourceNow(ctx context.Context, root string) (evidence.SourceState, error) {
	if g, ok := r.listGit().(cachedGit); ok {
		return g.source(ctx, root, g.reads.Redo)
	}
	return r.git.Source(ctx, root)
}

// listGit is the git List reads through.
func (r *Registry) listGit() Git {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reads == nil {
		return r.git
	}
	return cachedGit{Git: r.git, reads: r.reads}
}

// Heard drops what List kept that an event may have made old, and tells what
// that is. Service.Heard passes events on to it. It starts no git.
func (r *Registry) Heard(e evidence.Event) Stale {
	stale := staleAfter(e, r.repoOf)
	r.mu.Lock()
	reads := r.reads
	r.mu.Unlock()
	if reads != nil {
		reads.Forget(stale)
	}
	return stale
}

// repoOf returns the repository of a checkout, from memory, or "" when that
// is not known or its last run and git's lists disagree.
func (r *Registry) repoOf(checkout string) string {
	r.mu.Lock()
	repo, reads := r.byID[checkout].RepoID, r.reads
	r.mu.Unlock()
	if reads == nil {
		return repo
	}
	for _, listed := range reads.reposOf(checkout) {
		if repo != "" && repo != listed {
			return ""
		}
		repo = listed
	}
	return repo
}

// Repos lists the repositories of the known checkouts by the path of their
// main worktree, from memory.
func (r *Registry) Repos() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.byID {
		if c.Repo != "" && !slices.Contains(out, c.Repo) {
			out = append(out, c.Repo)
		}
	}
	slices.Sort(out)
	return out
}
