package checkout

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

var (
	sha     = strings.Repeat("a", 40)
	unknown = strings.Repeat("b", 40)
)

// Two checkouts of repo r1 (main worktree /r1) and one of r2; listed newest
// first, as the registry does.
func newService() (*Service, *fakeBoardGit) {
	fg := &fakeBoardGit{bases: map[string]string{"/r1": "main", "/r2": ""}}
	checkouts := fakeCheckouts{
		{ID: "c1", RepoID: "r1", ProjectID: "r1", Repo: "/r1", Path: "/wt/c1", Branch: "feature"},
		{ID: "c2", RepoID: "r2", ProjectID: "r2", Repo: "/r2", Path: "/r2", Branch: "main"},
		{ID: "c3", RepoID: "r1", ProjectID: "r1", Repo: "/r1", Path: "/r1", Branch: "main"},
		{ID: "gone", Path: "/wt/gone"},
	}
	files := fakeFiles{"/r1/.redpact/settings.json": `{"tests": {"unit": {"mode": "in-process", "command": "go test ./..."}}}`}
	return NewService(fg, files, checkouts), fg
}

type fakeFiles map[string]string

func (f fakeFiles) ReadFile(name string) ([]byte, error) {
	data, ok := f[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(data), nil
}

func TestGraph(t *testing.T) {
	s, fg := newService()
	fg.branches = []git.Branch{
		{Name: "main", SHA: sha},
		{Name: "feature", SHA: sha},
		{Name: "origin/feature", SHA: sha, Remote: true},
		{Name: "other", SHA: sha},
	}
	g, err := s.Graph(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if g.RepoID != "r1" || fg.graphed != "/r1" || fg.limit != git.MaxCommits {
		t.Fatalf("graph = %+v, read in %q limit %d", g, fg.graphed, fg.limit)
	}
	if len(g.Commits) != 1 || g.Commits[0].SHA != sha || !slices.Equal(g.Branches, fg.branches) {
		t.Fatalf("graph = %+v, want git's commit and branches", g)
	}
	if _, err := s.Graph(context.Background(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Graph(nope) error = %v, want ErrNotFound", err)
	}
}

func TestCommitRequests(t *testing.T) {
	s, _ := newService()
	ctx := context.Background()
	calls := map[string]func(repo, sha string) error{
		"changes":    func(repo, sha string) error { _, err := s.CommitChanges(ctx, repo, sha); return err },
		"resolution": func(repo, sha string) error { _, err := s.ResolutionChanges(ctx, repo, sha); return err },
		"tree":       func(repo, sha string) error { _, err := s.Tree(ctx, repo, sha); return err },
		"file":       func(repo, sha string) error { _, err := s.File(ctx, repo, sha, "a.txt"); return err },
		"image":      func(repo, blob string) error { _, err := s.Image(ctx, repo, blob); return err },
	}
	tests := []struct {
		name string
		repo string
		sha  string
		want error
	}{
		{"known", "r1", sha, nil},
		{"short sha", "r1", "abc123", ErrInvalid},
		{"ref name", "r1", "HEAD", ErrInvalid},
		{"unknown repo", "nope", sha, ErrNotFound},
		{"unknown commit", "r1", unknown, ErrNotFound},
	}
	for name, call := range calls {
		for _, tt := range tests {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				if err := call(tt.repo, tt.sha); !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
					t.Fatalf("error = %v, want %v", err, tt.want)
				}
			})
		}
	}
}

func TestFile(t *testing.T) {
	s, _ := newService()
	ctx := context.Background()
	tests := []struct {
		path string
		want error
	}{
		{"a.txt", nil},
		{"missing.txt", ErrNotFound},
		{"../etc/passwd", ErrInvalid},
		{"/etc/passwd", ErrInvalid},
		{"", ErrInvalid},
	}
	for _, tt := range tests {
		f, err := s.File(ctx, "r1", sha, tt.path)
		if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
			t.Errorf("File(%q) error = %v, want %v", tt.path, err, tt.want)
			continue
		}
		if err == nil && (f.Path != tt.path || !slices.Equal(f.Lines, []string{"x"})) {
			t.Errorf("File(%q) = %+v", tt.path, f)
		}
	}
}

func TestCheckoutChanges(t *testing.T) {
	s, fg := newService()
	ctx := context.Background()
	// The branch's commits against where it left the base.
	if _, err := s.CheckoutChanges(ctx, "c1"); err != nil || fg.branched != "/wt/c1 main" || fg.limit != git.MaxFiles {
		t.Fatalf("CheckoutChanges error %v, read %q limit %d", err, fg.branched, fg.limit)
	}
	// Without a base there is nothing to compare with.
	fg.branched = ""
	if got, err := s.CheckoutChanges(ctx, "c2"); err != nil || got.Files == nil || len(got.Files) != 0 || fg.branched != "" {
		t.Fatalf("CheckoutChanges(c2) = %+v, %v, read %q; want no files", got, err, fg.branched)
	}
	for _, id := range []string{"nope", "gone"} {
		if _, err := s.CheckoutChanges(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("CheckoutChanges(%s) error = %v, want ErrNotFound", id, err)
		}
	}
}

func TestProjects(t *testing.T) {
	s, _ := newService()
	ctx := context.Background()
	got, err := s.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Project{
		{ID: "r1", Name: "r1", Repos: []ProjectRepo{{ID: "r1", Name: "r1", Path: "/r1", Known: true}}},
		{ID: "r2", Name: "r2", Repos: []ProjectRepo{{ID: "r2", Name: "r2", Path: "/r2", Known: true}}},
	}
	if len(got) != len(want) {
		t.Fatalf("Projects = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Name != want[i].Name || !slices.Equal(got[i].Repos, want[i].Repos) {
			t.Fatalf("Projects[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	stack, err := s.Stack(ctx, "r1")
	if err != nil || stack.ProjectID != "r1" || stack.Services == nil || len(stack.Services) != 0 {
		t.Fatalf("Stack(r1) = %+v, %v; want no services", stack, err)
	}
	if _, err := s.Stack(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stack(nope) error = %v, want ErrNotFound", err)
	}
}

func TestCheckoutTreeAndFile(t *testing.T) {
	s, fg := newService()
	ctx := context.Background()
	tree, err := s.CheckoutTree(ctx, "c1")
	if err != nil || !slices.Equal(tree.Paths, []string{"w.txt"}) || fg.working != "/wt/c1" || fg.limit != git.MaxFiles {
		t.Fatalf("CheckoutTree = %+v, %v; read %q limit %d", tree, err, fg.working, fg.limit)
	}
	f, err := s.CheckoutFile(ctx, "c1", "w.txt")
	if err != nil || f.Path != "w.txt" || !slices.Equal(f.Lines, []string{"now"}) {
		t.Fatalf("CheckoutFile = %+v, %v", f, err)
	}
	tests := []struct {
		id, path string
		want     error
	}{
		{"c1", "gone.txt", ErrNotFound},
		{"c1", "../w.txt", ErrInvalid},
		{"c1", "", ErrInvalid},
		{"nope", "w.txt", ErrNotFound},
		{"gone", "w.txt", ErrNotFound},
	}
	for _, tt := range tests {
		if _, err := s.CheckoutFile(ctx, tt.id, tt.path); !errors.Is(err, tt.want) {
			t.Errorf("CheckoutFile(%s, %q) error = %v, want %v", tt.id, tt.path, err, tt.want)
		}
	}
	if _, err := s.CheckoutTree(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("CheckoutTree(nope) error = %v, want ErrNotFound", err)
	}
}

// A repository's tests come from the settings in its main worktree.
func TestTests(t *testing.T) {
	s, _ := newService()
	ctx := context.Background()
	got, err := s.Tests(ctx, "r1")
	if err != nil || !got.Found || !got.Valid || len(got.Tests) != 1 || got.Tests[0].Name != "unit" || !got.Tests[0].Default {
		t.Fatalf("Tests(r1) = %+v, %v", got, err)
	}
	got, err = s.Tests(ctx, "r2")
	if err != nil || got.Found || got.Tests == nil {
		t.Fatalf("Tests(r2) = %+v, %v; want not found with an empty list", got, err)
	}
	if _, err := s.Tests(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Tests(nope) error = %v, want ErrNotFound", err)
	}
}

// board reads a repository's board on its own: the inbox sorts and groups
// what it holds.
func board(t *testing.T, s *Service, id string) ([]Item, []string) {
	t.Helper()
	all := s.checkouts.List()
	c, err := findCheckout(id, all)
	if err != nil {
		t.Fatal(err)
	}
	base, err := s.git.Base(t.Context(), c.Repo)
	if err != nil {
		t.Fatal(err)
	}
	return s.work(t.Context(), id, base, all)
}

// A repository's board holds its checkouts off the base: not the base
// branch itself and not a checkout that is gone.
func TestWork(t *testing.T) {
	s, fg := newService()
	items, warnings := board(t, s, "r1")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %q, want none", warnings)
	}
	if len(items) != 1 || items[0].CheckoutID != "c1" || items[0].Base != "main" {
		t.Fatalf("items = %+v, want c1 only", items)
	}
	if fg.working != "/wt/c1" {
		t.Fatalf("read changes %q, want /wt/c1", fg.working)
	}
	// The files the branch's commits changed since it left the base.
	if want := []git.FileStat{{Path: "a.go", Insertions: 3, Deletions: 1}}; !reflect.DeepEqual(items[0].Files, want) || fg.branched != "/wt/c1 main" {
		t.Fatalf("files = %+v from %q, want %+v from /wt/c1 main", items[0].Files, fg.branched, want)
	}
	// Without a base there is nothing to be off.
	if items, warnings := board(t, s, "r2"); len(items) != 0 || len(warnings) != 0 {
		t.Fatalf("board of r2 = %+v, %q; want no items", items, warnings)
	}
}

type fakeCheckouts []evidence.Checkout

func (f fakeCheckouts) List() []evidence.Checkout { return f }

func (f fakeCheckouts) Heard(e evidence.Event) Stale {
	return staleAfter(e, func(id string) string {
		c, _ := f.Locate(id)
		return c.RepoID
	})
}

func (f fakeCheckouts) Locate(id string) (evidence.Checkout, bool) {
	for _, c := range f {
		if c.ID == id {
			return c, true
		}
	}
	return evidence.Checkout{}, false
}

type fakeBoardGit struct {
	// failWorking and failFiles make WorkingChanges and BranchFiles fail
	// for that worktree.
	failWorking string
	failFiles   string
	resolved    []string
	bases       map[string]string
	branches    []git.Branch
	limit       int
	graphed     string
	working     string
	branched    string
	// starts are where each worktree's branch was made and its tip.
	starts map[string][2]string
	// onWorking runs inside WorkingChanges; the board reads checkouts at
	// once, so the fields above and the count are kept under mu.
	onWorking func(dir string)
	mu        sync.Mutex
	nworking  int
}

// reads counts the checkouts read for boards.
func (g *fakeBoardGit) reads() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.nworking
}

func (g *fakeBoardGit) BranchFiles(_ context.Context, dir, base string, _ int) ([]git.FileStat, error) {
	g.mu.Lock()
	g.branched = dir + " " + base
	g.mu.Unlock()
	if dir == g.failFiles {
		return nil, errors.New("git diff failed")
	}
	return []git.FileStat{{Path: "a.go", Insertions: 3, Deletions: 1}}, nil
}

func (g *fakeBoardGit) Base(_ context.Context, repo string) (string, error) {
	return g.bases[repo], nil
}

func (g *fakeBoardGit) Start(_ context.Context, dir string) (string, string, error) {
	s := g.starts[dir]
	return s[0], s[1], nil
}

func (g *fakeBoardGit) Checkout(_ context.Context, dir string) (string, string, error) {
	g.resolved = append(g.resolved, dir)
	return filepath.Clean(dir), "", nil
}

func (g *fakeBoardGit) Graph(_ context.Context, repo string, limit int) ([]git.Commit, []git.Branch, bool, error) {
	g.graphed, g.limit = repo, limit
	return []git.Commit{{SHA: sha}}, slices.Clone(g.branches), false, nil
}

func (g *fakeBoardGit) HasCommit(_ context.Context, repo, s string) (bool, error) {
	return s == sha, nil
}

func (g *fakeBoardGit) CommitChanges(_ context.Context, repo, s string, limit int) (git.Changes, error) {
	return git.Changes{Files: []git.FileChange{}}, nil
}

func (g *fakeBoardGit) ResolutionChanges(_ context.Context, repo, s string, limit int) (git.Changes, error) {
	return git.Changes{Files: []git.FileChange{}}, nil
}

func (g *fakeBoardGit) Tree(_ context.Context, repo, s string, limit int) (git.Tree, error) {
	return git.Tree{Paths: []string{"a.txt"}}, nil
}

func (g *fakeBoardGit) File(_ context.Context, repo, s, path string) ([]string, bool, error) {
	if path != "a.txt" {
		return nil, false, nil
	}
	return []string{"x"}, true, nil
}

func (g *fakeBoardGit) Image(_ context.Context, repo, blob string) ([]byte, bool, error) {
	return []byte("png"), blob == sha, nil
}

func (g *fakeBoardGit) BranchChanges(_ context.Context, dir, base string, limit int) (git.Changes, error) {
	g.branched, g.limit = dir+" "+base, limit
	return git.Changes{Files: []git.FileChange{}}, nil
}

func (g *fakeBoardGit) WorkingChanges(_ context.Context, dir string, limit int) (git.Changes, error) {
	g.mu.Lock()
	g.working, g.limit = dir, limit
	g.nworking++
	hook := g.onWorking
	g.mu.Unlock()
	if hook != nil {
		hook(dir)
	}
	if dir == g.failWorking {
		return git.Changes{}, errors.New("git status failed")
	}
	return git.Changes{Files: []git.FileChange{}}, nil
}

func (g *fakeBoardGit) WorkingTree(_ context.Context, dir string, limit int) (git.Tree, error) {
	g.working, g.limit = dir, limit
	return git.Tree{Paths: []string{"w.txt"}}, nil
}

func (g *fakeBoardGit) WorkingFile(_ context.Context, dir, path string) ([]string, bool, error) {
	if path != "w.txt" {
		return nil, false, nil
	}
	return []string{"now"}, true, nil
}

func TestMergedWorkSurvivesMissingWorktree(t *testing.T) {
	s, fg := newService()
	c := &s.checkouts.(fakeCheckouts)[0]
	c.Report = &evidence.ReportRef{ID: c.ID, State: evidence.ReportStateMerged}
	c.Delivery = &evidence.Delivery{State: evidence.DeliveryStateMerged}
	fg.failWorking = c.Path
	for _, repo := range []string{"/r1", ""} {
		c.Repo = repo
		items, _ := board(t, s, "r1")
		if len(items) != 1 || items[0].Report != c.Report {
			t.Fatalf("missing merged report: %+v", items)
		}
	}
}
