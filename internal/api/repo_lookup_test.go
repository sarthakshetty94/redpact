package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wo658/redpact/internal/evidence"
)

// countingCheckouts counts how often every checkout is listed, which reads
// the git of each worktree.
type countingCheckouts struct {
	fakeCheckouts
	lists int
}

func (c *countingCheckouts) List() []evidence.Checkout {
	c.lists++
	return c.fakeCheckouts.List()
}

func (c *countingCheckouts) Known() []evidence.Checkout { return c.fakeCheckouts.List() }

// Routes that only turn a repository's ID into its path do not wait for the
// git of every worktree, and still refuse a repository without a checkout.
func TestRepositoryRoutesListNoCheckouts(t *testing.T) {
	for _, tt := range []struct {
		name, path string
		want       int
	}{
		{"base app", "/api/v1/repos/r1/baseApp", http.StatusOK},
		{"base app of an unknown repository", "/api/v1/repos/nope/baseApp", http.StatusNotFound},
		{"local values", "/api/v1/repos/r1/localValues", http.StatusOK},
		{"local values of an unknown repository", "/api/v1/repos/nope/localValues", http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkouts := &countingCheckouts{fakeCheckouts: fakeCheckouts{
				"a": {ID: "a", Path: "/gone"},
				"b": {ID: "b", Path: "/wt/b", RepoID: "r1", Repo: "/repo"},
			}}
			h := New(Config{Token: token, Checkouts: checkouts, BaseApps: &fakeBaseApps{}, LocalValues: &fakeVault{values: map[string]string{}}}, 80)
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:80"+tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("status %d, want %d: %s", w.Code, tt.want, w.Body)
			}
			if checkouts.lists != 0 {
				t.Errorf("listed every checkout %d times, want 0", checkouts.lists)
			}
		})
	}
}
