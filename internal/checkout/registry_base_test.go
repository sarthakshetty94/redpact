package checkout

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

// basesGit is a repository whose base branch changes. tips and counts are
// by branch; a branch in neither cannot be read.
type basesGit struct {
	*fakeGit
	base    string
	baseErr error
	tips    map[string]string
	counts  map[string][2]int
	reads   atomic.Int32
}

func (g *basesGit) Base(context.Context, string) (string, error) {
	g.reads.Add(1)
	return g.base, g.baseErr
}

func (g *basesGit) Resolve(_ context.Context, _, rev string) (string, error) {
	return g.tips[strings.TrimSuffix(rev, "^{commit}")], nil
}

func (g *basesGit) Divergence(_ context.Context, _, base string) (int, int, error) {
	n, ok := g.counts[base]
	if !ok {
		return 0, 0, errors.New("unknown revision " + base)
	}
	return n[0], n[1], nil
}

func newBasesGit(branch string) *basesGit {
	return &basesGit{
		fakeGit: &fakeGit{branches: map[string]string{"/wt/a": branch}},
		base:    "main",
		tips:    map[string]string{"main": "m1", "develop": "d1", "twin": "m1"},
		counts:  map[string][2]int{"main": {1, 0}, "develop": {4, 3}, "twin": {1, 0}},
	}
}

func testedOnMain() evidence.Run {
	r := run("r1", "aaaaaaaaaaaa", "/wt/a", evidence.StatusFinished, t0)
	r.Base = &evidence.BaseRef{Branch: "main", Commit: "m1"}
	return r
}

// A checkout stands against the base branch as it is picked now. Its
// verdict holds only while that base is known to be at the commit the run
// was compared with.
func TestCheckoutFollowsTheBase(t *testing.T) {
	ready := evidence.Verdict{State: evidence.StateReady, Reasons: []evidence.Reason{}}
	moved := evidence.Verdict{State: evidence.StateStale, Reasons: []evidence.Reason{evidence.ReasonBaseMoved}}
	branch := func(s string) *string { return &s }
	tests := []struct {
		name          string
		branch        string
		change        func(g *basesGit)
		base          *string
		ahead, behind *int
		verdict       evidence.Verdict
	}{
		{name: "unchanged", branch: "feature", change: func(*basesGit) {}, base: branch("main"), ahead: ptr(1), behind: ptr(0), verdict: ready},
		{name: "another base", branch: "feature", change: func(g *basesGit) { g.base = "develop" }, base: branch("develop"), ahead: ptr(4), behind: ptr(3), verdict: moved},
		{name: "another base at the tested commit", branch: "feature", change: func(g *basesGit) { g.base = "twin" }, base: branch("twin"), ahead: ptr(1), behind: ptr(0), verdict: ready},
		{name: "the picked base cannot be counted against", branch: "feature", change: func(g *basesGit) { g.base = "deleted" }, base: branch("deleted"), verdict: moved},
		{name: "the same base no longer resolves", branch: "feature", change: func(g *basesGit) {
			delete(g.tips, "main")
			delete(g.counts, "main")
		}, base: branch("main"), ahead: ptr(1), behind: ptr(0), verdict: moved},
		{name: "the base cannot be read", branch: "feature", change: func(g *basesGit) { g.base, g.baseErr = "", errors.New("broken config") }, verdict: moved},
		{name: "no base any more", branch: "feature", change: func(g *basesGit) { g.base = "" }, verdict: moved},
		{name: "the base's own checkout keeps its verdict", branch: "main", change: func(g *basesGit) { g.tips["main"] = "m2" }, base: branch("main"), ahead: ptr(1), behind: ptr(0), verdict: ready},
		{name: "the old base's own checkout", branch: "main", change: func(g *basesGit) { g.base = "develop" }, base: branch("develop"), ahead: ptr(4), behind: ptr(3), verdict: moved},
		{name: "the new base's own checkout", branch: "develop", change: func(g *basesGit) { g.base = "develop" }, base: branch("develop"), ahead: ptr(4), behind: ptr(3), verdict: moved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fg := newBasesGit(tt.branch)
			r := New(fg, &fakeStore{}, fakeClock{})
			r.Note(context.Background(), testedOnMain())
			tt.change(fg)

			got, _ := r.Get("aaaaaaaaaaaa")
			for from, c := range map[string]evidence.Checkout{"Get": got, "List": r.List()[0]} {
				if !reflect.DeepEqual(c.Base, tt.base) || !reflect.DeepEqual(c.Ahead, tt.ahead) || !reflect.DeepEqual(c.Behind, tt.behind) {
					t.Errorf("%s: base, ahead, behind = %s, %s, %s; want %s, %s, %s", from,
						show(c.Base), show(c.Ahead), show(c.Behind), show(tt.base), show(tt.ahead), show(tt.behind))
				}
				if !reflect.DeepEqual(*c.Verdict, tt.verdict) {
					t.Errorf("%s: verdict = %+v, want %+v", from, *c.Verdict, tt.verdict)
				}
			}
		})
	}
}

// Lists that keep git's answers read the base once per repository, however
// many checkouts it has.
func TestListReadsTheBaseOnce(t *testing.T) {
	fg := newBasesGit("feature")
	r := New(fg, &fakeStore{}, fakeClock{})
	r.Note(context.Background(), testedOnMain())
	r.Note(context.Background(), run("r2", "bbbbbbbbbbbb", "/wt/b", evidence.StatusFinished, t0))
	r.CacheReads(2 * time.Second)
	fg.reads.Store(0)

	r.List()
	r.List()
	if n := fg.reads.Load(); n != 1 {
		t.Fatalf("base read %d times, want 1", n)
	}
}

// With real git: picking a base and clearing it again both show, and
// listing again while reads are kept starts no git process.
func TestCheckoutFollowsThePickedBaseInGit(t *testing.T) {
	started := logGit(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	do := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	do("init", "-q", "-b", "main")
	do("commit", "-q", "--allow-empty", "-m", "first")
	tip := do("rev-parse", "main")
	do("checkout", "-q", "-b", "develop")
	for range 3 {
		do("commit", "-q", "--allow-empty", "-m", "develop")
	}
	do("checkout", "-q", "-b", "feature", "main")
	do("commit", "-q", "--allow-empty", "-m", "feature")

	ctx := context.Background()
	cli := git.NewTracked()
	r := New(cli, &fakeStore{}, fakeClock{})
	id := evidence.CheckoutID(repo)
	finished := run("r1", id, repo, evidence.StatusFinished, t0)
	finished.Base = &evidence.BaseRef{Branch: "main", Commit: tip}
	r.Note(ctx, finished)

	for _, step := range []struct {
		pick, base string
		behind     int
		verdict    evidence.State
	}{
		{pick: "develop", base: "develop", behind: 3, verdict: evidence.StateStale},
		{pick: "", base: "main", behind: 0, verdict: evidence.StateReady},
	} {
		if err := cli.SetBase(ctx, repo, step.pick); err != nil {
			t.Fatal(err)
		}
		got, _ := r.Get(id)
		for from, c := range map[string]evidence.Checkout{"Get": got, "List": r.List()[0]} {
			if show(c.Base) != step.base || c.Ahead == nil || *c.Ahead != 1 || c.Behind == nil || *c.Behind != step.behind {
				t.Errorf("picked %q, %s: base, ahead, behind = %s, %s, %s; want %s, 1, %d", step.pick, from,
					show(c.Base), show(c.Ahead), show(c.Behind), step.base, step.behind)
			}
			if c.Verdict.State != step.verdict {
				t.Errorf("picked %q, %s: verdict = %s, want %s", step.pick, from, c.Verdict.State, step.verdict)
			}
		}
	}

	r.CacheReads(2 * time.Second)
	r.List()
	before := started()
	r.List()
	if n := started() - before; before == 0 || n != 0 {
		t.Fatalf("listing again started git %d times after %d, want 0", n, before)
	}
}

// logGit puts a git on PATH that logs each start and runs the real one,
// and returns how many started so far.
func logGit(t *testing.T) func() int {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	script := "#!/bin/sh\necho start >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil { //nolint:gosec // it must run
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "\n")
	}
}

// show prints what a pointer holds, "none" when it is nil.
func show[T any](p *T) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprint(*p)
}
