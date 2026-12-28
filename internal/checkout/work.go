package checkout

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

// boardReaders bounds the checkouts a board reads at once. Each read is a
// few git processes; more at once only queues them behind the CPU.
const boardReaders = 8

// CacheBoard makes boards reuse what git answered about a checkout for up
// to ttl, and share reads that overlap: every open tab asks for the same
// inbox at once. Agent states are still worked out afresh. Call it
// before the service is used.
func (s *Service) CacheBoard(ttl time.Duration) {
	s.boardReads = NewCache(s.now, ttl)
}

// Heard drops what lists and boards kept that an event may have made old, so
// a client that refreshes on it sees the change. It suits Bus.Before.
func (s *Service) Heard(e evidence.Event) {
	stale := s.checkouts.Heard(e)
	if e.Type == evidence.CheckoutChanged && e.CheckoutID == "" && e.RepoID == "" {
		// A change no repository is named for may be a kept service list.
		s.listsMu.Lock()
		s.listsAt = time.Time{}
		s.listsMu.Unlock()
	}
	if s.boardReads != nil {
		s.boardReads.Forget(stale)
	}
}

// read is one board entry's answer: an item or why it could not be read.
type read struct {
	item Item
	err  error
}

// items reads the checkouts' places on the board at once, at most
// boardReaders at a time, and answers in the checkouts' order.
func (s *Service) items(ctx context.Context, cs []evidence.Checkout, base string) []read {
	out := make([]read, len(cs))
	slots := make(chan struct{}, boardReaders)
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			it, err := s.item(ctx, c, base)
			out[i] = read{item: it, err: err}
		}()
	}
	wg.Wait()
	return out
}

// item reads one checkout's place on its repository's board.
func (s *Service) item(ctx context.Context, c evidence.Checkout, base string) (Item, error) {
	g, err := s.gitOf(ctx, c, base)
	if err != nil {
		return Item{}, err
	}
	agentID := ""
	if s.Agents != nil {
		agentID = s.Agents.Running(c.ID)
	}
	it := NewItem(c, base, g.working)
	it.Files = slices.Clone(g.files)
	// Merged by git, whoever merged it. A branch whose start cannot be read
	// is not claimed merged; its delivery or report may still say so.
	if start, tip, err := s.git.Start(ctx, c.Path); err == nil {
		it.Landed = git.Landed(start, tip, it.Ahead)
	}
	return WithAgent(it, s.now(), agentID), nil
}

// checkoutGit is what git says about a checkout against its base branch.
type checkoutGit struct {
	working git.Changes
	files   []git.FileStat
}

// gitOf reads what git says about c, through the board cache when there is
// one.
func (s *Service) gitOf(ctx context.Context, c evidence.Checkout, base string) (checkoutGit, error) {
	if s.boardReads == nil {
		return s.readGit(ctx, c.Path, base)
	}
	v, err := s.boardReads.Do(owner{repo: c.RepoID, checkout: c.ID}, key(c.Path, base), func() (any, error) {
		return s.readGit(ctx, c.Path, base)
	})
	g, _ := v.(checkoutGit)
	return g, err
}

func (s *Service) readGit(ctx context.Context, dir, base string) (checkoutGit, error) {
	working, err := s.git.WorkingChanges(ctx, dir, git.MaxFiles)
	if err != nil {
		return checkoutGit{}, err
	}
	files, err := s.git.BranchFiles(ctx, dir, base, git.MaxFiles)
	if err != nil {
		return checkoutGit{}, err
	}
	return checkoutGit{working: working, files: files}, nil
}
