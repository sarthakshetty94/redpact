package report

import (
	"context"
	"errors"
	"testing"

	"github.com/wo658/redpact/internal/evidence"
)

// readingCheckouts reads the code as the registry does for a verdict, with
// something happening before or after that read.
type readingCheckouts struct {
	fakeCheckouts
	before, after func()
}

func (f readingCheckouts) GetWith(id string, source readSource) (evidence.Checkout, bool) {
	f.before()
	_, _ = source(context.Background(), root)
	f.after()
	return f.Get(id)
}

// Get shows one read of the code, which must not be older than the report,
// and must not be a read that failed.
func TestGetSharesTheSource(t *testing.T) {
	nothing := func() {}
	tests := []struct {
		name          string
		before, after func(h *harness)
		wantHead      string
	}{
		{name: "one read is shared", after: func(h *harness) { h.git.source = headB }, wantHead: "c1"},
		{
			name:     "a failed read is tried again",
			before:   func(h *harness) { h.git.err = errors.New("timed out") },
			after:    func(h *harness) { h.git.err = nil },
			wantHead: "c1",
		},
		{
			name: "a summary submitted meanwhile is not called stale",
			after: func(h *harness) {
				h.git.source = headB
				if _, err := h.Submit(context.Background(), root, "second", FormatMarkdown); err != nil {
					t.Error(err)
				}
			},
			wantHead: "c1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			if _, err := h.Submit(context.Background(), root, "first", FormatMarkdown); err != nil {
				t.Fatal(err)
			}
			hook := func(f func(*harness)) func() {
				if f == nil {
					return nothing
				}
				return func() { f(h) }
			}
			h.deps.Checkouts = readingCheckouts{fakeCheckouts: h.checkouts, before: hook(tt.before), after: hook(tt.after)}
			v, err := h.Get(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if v.Facts.Head != tt.wantHead || v.Summary.Stale {
				t.Fatalf("head %q, stale %v; want %q, not stale", v.Facts.Head, v.Summary.Stale, tt.wantHead)
			}
		})
	}
}

// Merges are decided on what Stored returns, so it reads the code each time.
func TestStoredReadsTheSourceAfresh(t *testing.T) {
	h := newHarness()
	for _, want := range []evidence.SourceState{headA, headB} {
		h.git.source = want
		if _, now, err := h.Stored(context.Background(), id); err != nil || now != want {
			t.Fatalf("Stored read %+v, %v; want %+v", now, err, want)
		}
	}
	if _, _, err := h.Stored(context.Background(), "bbbbbbbbbbbb"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stored of an unknown checkout: error = %v, want ErrNotFound", err)
	}
}
