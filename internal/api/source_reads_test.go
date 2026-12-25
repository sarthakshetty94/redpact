package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
	"github.com/wo658/redpact/internal/report"
	"github.com/wo658/redpact/internal/runner"
)

// sourceGit is the real git, counting how often a worktree's code is hashed.
type sourceGit struct {
	git.CLI
	sources int
}

func (g *sourceGit) Source(ctx context.Context, dir string) (evidence.SourceState, error) {
	g.sources++
	return g.CLI.Source(ctx, dir)
}

type noVerdicts struct{}

func (noVerdicts) Fill(context.Context, string, []git.Commit) {}

type noRuns struct{}

func (noRuns) Latest(string, int) []evidence.Run { return nil }

type noCheckoutStore struct{}

func (noCheckoutStore) SaveCheckouts([]evidence.Checkout) error { return nil }

type memReports map[string]report.Report

func (m memReports) SaveReport(id string, r report.Report) error {
	m[id] = r
	return nil
}

func (m memReports) LoadReport(id string) (report.Report, bool, error) {
	r, ok := m[id]
	return r, ok, nil
}

func (m memReports) ReportIDs() ([]string, error) { return nil, nil }

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// Hashing a worktree is the slow part of a request about one, so a request
// does it at most once, and it does it again for every request: what it
// answers must follow the code.
func TestRequestReadsTheSourceOnce(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "first")
	runGit(t, root, "checkout", "-q", "-b", "feature")
	tested, err := git.CLI{}.Source(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	id := evidence.CheckoutID(root)
	reads := &sourceGit{}
	registry := checkout.New(reads, noCheckoutStore{}, fixedClock(at))
	reports := report.New(report.Deps{
		Git: reads, Checkouts: registry, Runs: noRuns{}, Verdicts: noVerdicts{}, Clock: fixedClock(at),
		// The conflict stands only while the worktree holds the tested commit.
		Store: memReports{id: {
			Version: 1, Summary: &report.Summary{Text: "s", At: at, Source: tested}, SubmittedAt: at, UpdatedAt: at,
			Delivery: &evidence.Delivery{State: evidence.DeliveryStateConflict, How: evidence.HowMerge, Into: "main", Head: tested.Commit, Version: 1},
		}},
	})
	registry.UseReports(reports)
	registry.Note(t.Context(), evidence.Run{Info: evidence.Info{
		ID: "r1", CheckoutID: id, Worktree: root, Status: evidence.StatusFinished, Scope: config.ScopeFull, FinishedAt: at,
		Source:  &evidence.Source{Start: &tested, End: &tested},
		Verdict: evidence.Verdict{State: evidence.StateReady, Reasons: []evidence.Reason{}},
	}})
	h := New(Config{
		Token: token, Checkouts: registry, Reports: reports, Services: &fakeSessionServices{},
		Worktrees: &fakeWorktrees{loaded: runner.Loaded{Root: root}},
	}, 80)
	ask := func(t *testing.T, method, path string, wantSources int, out any) {
		t.Helper()
		reads.sources = 0
		req := httptest.NewRequest(method, "http://127.0.0.1:80/api/v1"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
		if reads.sources != wantSources {
			t.Errorf("%s %s read the worktree's code %d times, want %d", method, path, reads.sources, wantSources)
		}
	}

	steps := []struct {
		name   string
		change func()
		moved  bool
	}{
		{name: "on the tested code", change: func() {}},
		{name: "after a commit", moved: true, change: func() {
			if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			runGit(t, root, "add", "new.txt")
			runGit(t, root, "commit", "-q", "-m", "second")
		}},
	}
	for _, step := range steps {
		step.change()
		t.Run("status "+step.name, func(t *testing.T) {
			var got StatusAnswer
			ask(t, http.MethodGet, "/checkouts/"+id+"/status", 1, &got)
			if got.Report == nil || (got.Report.Delivery == nil) != step.moved {
				t.Errorf("report = %+v, want a standing delivery: %v", got.Report, !step.moved)
			}
		})
		t.Run("report "+step.name, func(t *testing.T) {
			var got struct {
				Summary struct{ Stale bool }
				Facts   struct{ Verdict evidence.Verdict }
			}
			ask(t, http.MethodGet, "/reports/"+id, 1, &got)
			if got.Summary.Stale != step.moved || (got.Facts.Verdict.State == evidence.StateReady) == step.moved {
				t.Errorf("stale %v with verdict %q, want both to follow the code (moved: %v)", got.Summary.Stale, got.Facts.Verdict.State, step.moved)
			}
		})
		t.Run("start services "+step.name, func(t *testing.T) {
			var got ServicesView
			ask(t, http.MethodPost, "/checkouts/"+id+"/services:start", 0, &got)
		})
	}
}
