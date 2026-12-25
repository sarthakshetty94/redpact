package checkout

import (
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

// AgentState is whether an agent is working in the checkout.
type AgentState string

const (
	AgentStateIdle AgentState = "idle"
	// AgentStateEditing: files in the worktree changed within ActiveWindow, most
	// likely the user's own agent at work. Redpact cannot see that agent,
	// so this is a guess from the files.
	AgentStateEditing AgentState = "editing"
	// AgentStateWorking: an agent Redpact started runs in the checkout.
	AgentStateWorking AgentState = "working"
)

// ActiveWindow is how recent a change must be for Editing.
const ActiveWindow = 2 * time.Minute

// Item is one checkout on the board.
type Item struct {
	CheckoutID string `json:"checkoutId"`
	// Path is the worktree's folder.
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
	// Title is the branch name: work is named by its branch. It stays for
	// clients that still read it.
	Title      string     `json:"title"`
	AgentState AgentState `json:"agentState"`
	// AgentID is the agent Redpact started that runs in the checkout.
	AgentID string `json:"agentId,omitempty"`
	// Delivery is where the merge manager stands with the work; its state
	// is none when nothing was asked.
	Delivery evidence.Delivery `json:"delivery"`
	Ahead    *int              `json:"ahead" tstype:"number | null,required"`
	// Landed: the branch's own commits are on its base (git.Landed),
	// merged through Redpact or not.
	Landed        bool                `json:"landed"`
	Behind        *int                `json:"behind" tstype:"number | null,required"`
	Verdict       *evidence.Verdict   `json:"verdict" tstype:"evidence.Verdict | null,required"`
	Report        *evidence.ReportRef `json:"report" tstype:"evidence.ReportRef | null,required"`
	QueuePosition *int                `json:"queuePosition" tstype:"number | null,required"`
	Files         []git.FileStat      `json:"files"`
	Uncommitted   *Uncommitted        `json:"uncommitted" tstype:"Uncommitted | null,required"`
	UpdatedAt     time.Time           `json:"updatedAt"`
}

// Uncommitted sums a worktree's changes that are not committed yet.
type Uncommitted struct {
	Files      int       `json:"files"`
	Insertions int       `json:"insertions"`
	Deletions  int       `json:"deletions"`
	At         time.Time `json:"at"`
}

// NewItem builds a checkout's item from its uncommitted changes.
func NewItem(c evidence.Checkout, base string, working git.Changes) Item {
	it := Item{
		CheckoutID:    c.ID,
		Path:          c.Path,
		Branch:        c.Branch,
		Base:          base,
		Title:         c.Branch,
		AgentState:    AgentStateIdle,
		Delivery:      evidence.NoDelivery(),
		Ahead:         c.Ahead,
		Behind:        c.Behind,
		Verdict:       c.Verdict,
		Report:        c.Report,
		QueuePosition: c.QueuePosition,
		Files:         []git.FileStat{},
		UpdatedAt:     c.UpdatedAt,
	}
	if c.Delivery != nil {
		it.Delivery = c.Delivery.Whole()
	}
	if len(working.Files) > 0 {
		// The files say when they changed; a worktree with only deletions
		// falls back to its last run.
		u := Uncommitted{Files: len(working.Files), At: c.UpdatedAt}
		if !working.ChangedAt.IsZero() {
			u.At = working.ChangedAt
		}
		for _, f := range working.Files {
			ins, del := LineStats(f.Old, f.New)
			u.Insertions += ins
			u.Deletions += del
		}
		it.Uncommitted = &u
	}
	return it
}

// LineStats counts the lines only in new as insertions and those only in old
// as deletions. It compares lines as multisets, which ignores moves: enough
// for a summary and linear in the file size, unlike a full diff.
func LineStats(old, new []string) (insertions, deletions int) {
	seen := map[string]int{}
	for _, l := range old {
		seen[l]++
	}
	for _, l := range new {
		if seen[l] > 0 {
			seen[l]--
			continue
		}
		insertions++
	}
	for _, n := range seen {
		deletions += n
	}
	return insertions, deletions
}

// WithAgent fills the item's agent state as of now; agentID is an agent
// Redpact started that runs in the checkout, or empty.
func WithAgent(it Item, now time.Time, agentID string) Item {
	it.AgentID = agentID
	switch {
	case agentID != "":
		it.AgentState = AgentStateWorking
	case it.Uncommitted != nil && now.Sub(it.Uncommitted.At) <= ActiveWindow:
		it.AgentState = AgentStateEditing
	default:
		it.AgentState = AgentStateIdle
	}
	return it
}
