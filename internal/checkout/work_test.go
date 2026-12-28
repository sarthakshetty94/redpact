package checkout

import (
	"sync"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/evidence"
)

// boardService has three checkouts off the base branch of one repository.
func boardService() (*Service, *fakeBoardGit) {
	git := &fakeBoardGit{bases: map[string]string{"/r1": "main"}}
	checkouts := fakeCheckouts{
		{ID: "a", RepoID: "r1", Repo: "/r1", Path: "/wt/a", Branch: "fa"},
		{ID: "b", RepoID: "r1", Repo: "/r1", Path: "/wt/b", Branch: "fb"},
		{ID: "c", RepoID: "r1", Repo: "/r1", Path: "/wt/c", Branch: "fc"},
	}
	return NewService(git, fakeFiles{}, checkouts), git
}

// The board reads its checkouts at once rather than one after another,
// and still lists them in the checkouts' order.
func TestWorkReadsCheckoutsAtOnce(t *testing.T) {
	s, git := boardService()
	const n = 3
	var (
		mu      sync.Mutex
		arrived int
		once    sync.Once
		all     = make(chan struct{})
		alone   bool
	)
	git.onWorking = func(string) {
		mu.Lock()
		arrived++
		if arrived == n {
			once.Do(func() { close(all) })
		}
		mu.Unlock()
		select {
		case <-all:
		case <-time.After(2 * time.Second):
			mu.Lock()
			alone = true
			mu.Unlock()
		}
	}

	items, _ := board(t, s, "r1")
	if alone {
		t.Fatal("a checkout was read alone, want the checkouts read at once")
	}
	var got []string
	for _, it := range items {
		got = append(got, it.CheckoutID)
	}
	if len(got) != n || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("items = %v, want [a b c] in the checkouts' order", got)
	}
}

type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// With CacheBoard, boards asked for within the time to live share git's
// answers; an event that says a checkout changed, or the time passing,
// reads git again.
func TestCacheBoardSharesReads(t *testing.T) {
	for _, tc := range []struct {
		name  string
		then  func(s *Service, c *stepClock)
		reads int
	}{
		{"asked again at once", func(*Service, *stepClock) {}, 3},
		{"after the time to live", func(_ *Service, c *stepClock) { c.add(3 * time.Second) }, 6},
		{"after a run finished", func(s *Service, _ *stepClock) { s.Heard(evidence.Event{Type: evidence.RunFinished}) }, 6},
		{"after a checkout changed", func(s *Service, _ *stepClock) { s.Heard(evidence.Event{Type: evidence.CheckoutChanged}) }, 6},
		{"after a log line", func(s *Service, _ *stepClock) { s.Heard(evidence.Event{Type: evidence.TestLog}) }, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, git := boardService()
			clock := &stepClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
			s.Now = clock.Now
			s.CacheBoard(2 * time.Second)

			board(t, s, "r1")
			tc.then(s, clock)
			board(t, s, "r1")
			if got := git.reads(); got != tc.reads {
				t.Fatalf("checkouts read %d times, want %d", got, tc.reads)
			}
		})
	}
}

// Without CacheBoard every board reads git afresh.
func TestWorkReadsAfreshByDefault(t *testing.T) {
	s, git := boardService()
	for range 2 {
		board(t, s, "r1")
	}
	if got := git.reads(); got != 6 {
		t.Fatalf("checkouts read %d times, want 6", got)
	}
}

// The graph finds its repository in memory, so it lists no checkout.
func TestGraphListsNoCheckout(t *testing.T) {
	s, _ := boardService()
	checkouts := &countingCheckouts{fakeCheckouts: s.checkouts.(fakeCheckouts)}
	s.checkouts = checkouts
	if _, err := s.Graph(t.Context(), "r1"); err != nil || checkouts.lists != 0 {
		t.Fatalf("lists = %d, error = %v; want none", checkouts.lists, err)
	}
}
