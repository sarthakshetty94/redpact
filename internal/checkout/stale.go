package checkout

import (
	"github.com/wo658/redpact/internal/evidence"
)

// owner is whose state a kept read tells. checkout is empty for what a
// repository's worktrees share, such as its base branch. An empty repo is
// not known, so the read is old after any change.
type owner struct{ repo, checkout string }

// reach is how far a change may go.
type reach int

const (
	nowhere reach = iota
	// oneCheckout is a checkout's files, with what its repository shares:
	// that is cheap to read, and the branch may have switched as well.
	oneCheckout
	oneRepository
	everywhere
)

// Stale names the kept reads a change may have made old.
type Stale struct {
	reach reach
	owner owner
}

// staleAfter tells what an event may have made old; repoOf finds a
// checkout's repository, or "". It is the one place that sorts events, and
// when in doubt it names more: a slow read costs less than an old verdict.
func staleAfter(e evidence.Event, repoOf func(checkout string) string) Stale {
	s := Stale{owner: owner{repo: e.RepoID, checkout: e.CheckoutID}}
	switch e.Type {
	case evidence.RunQueued, evidence.RunStarted:
		// These move no ref. The run was asked for after an edit, though,
		// so the checkout's own files are read again.
		s.reach = oneCheckout
	case evidence.RunFinished, evidence.AgentFinished,
		evidence.ReportUpdated, evidence.MergeState, evidence.CheckoutChanged:
		// A run's commands and an agent may commit, a merge moves the base
		// branch, and a worktree's HEAD or index changes with a commit too.
		// Every worktree's code and divergence follow the shared refs.
		s.reach = oneRepository
	default:
		return Stale{}
	}
	if s.owner.repo == "" && e.CheckoutID != "" {
		s.owner.repo = repoOf(e.CheckoutID)
	}
	if s.owner.repo == "" {
		return Stale{reach: everywhere}
	}
	return s
}

// covers reports whether a read about o may be old.
func (s Stale) covers(o owner) bool {
	switch s.reach {
	case nowhere:
		return false
	case everywhere:
		return true
	}
	if o.repo == "" {
		return true
	}
	if o.repo != s.owner.repo {
		return false
	}
	return s.reach == oneRepository || o.checkout == "" || o.checkout == s.owner.checkout
}
