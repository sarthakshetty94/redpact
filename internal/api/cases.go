package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/report"
)

// getLog serves a test's log.
func (h *handler) getLog(w http.ResponseWriter, r *http.Request) {
	data, err := h.Runs.Log(r.PathValue("id"), r.PathValue("test"))
	if err != nil {
		writeAppError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(data)
}

// failureChoice names failed cases of one test of a run by their index in
// the test's cases.
type failureChoice struct {
	Run   string `json:"run"`
	Test  string `json:"test"`
	Cases []int  `json:"cases"`
}

// failureText writes the change request for chosen failures of one of the
// checkout's runs. It answers the request itself when it returns false.
func (h *handler) failureText(w http.ResponseWriter, checkout string, choice failureChoice) (string, bool) {
	invalid := func(format string, args ...any) (string, bool) {
		writeError(w, http.StatusBadRequest, "invalid_request", "failures: "+fmt.Sprintf(format, args...))
		return "", false
	}
	if len(choice.Cases) == 0 {
		return invalid("cases must name at least one case")
	}
	run, err := h.Runs.Run(choice.Run)
	if err != nil {
		writeAppError(w, err)
		return "", false
	}
	if run.CheckoutID != checkout {
		return invalid("run %s belongs to checkout %s, not %s", run.ID, run.CheckoutID, checkout)
	}
	idx := slices.IndexFunc(run.Tests, func(t evidence.Test) bool { return t.Name == choice.Test })
	if idx < 0 {
		return invalid("run %s has no test %q", run.ID, choice.Test)
	}
	test := run.Tests[idx]
	// A log that cannot be read costs the excerpts, not the request.
	log, _ := h.Runs.Log(run.ID, test.Name)
	var failures []report.Failure
	seen := map[int]bool{}
	for _, n := range choice.Cases {
		if n < 0 || n >= len(test.Cases) {
			return invalid("test %s has %d failed cases; there is no case %d", test.Name, len(test.Cases), n)
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		f := report.Failure{Test: test.Name, Case: test.Cases[n]}
		if c := test.Cases[n]; c.Log != nil {
			f.Log = string(evidence.Lines(log, *c.Log))
		}
		failures = append(failures, f)
	}
	base := "the base branch"
	if run.Base != nil {
		base = run.Base.Branch
	}
	return report.FailureRequest(base, failures), true
}

// joinText puts a person's note before the generated text.
func joinText(note, text string) string {
	if strings.TrimSpace(note) == "" {
		return text
	}
	return strings.TrimRight(note, "\n") + "\n\n" + text
}
