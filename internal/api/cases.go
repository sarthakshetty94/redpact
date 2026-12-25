package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/runner"
)

// notFoundf is an error writeAppError answers with not_found.
func notFoundf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{runner.ErrNotFound}, args...)...)
}

// getLog serves a test's log, or part of it: ?case=<index> gives the lines
// of one failed case, ?from=<line>&to=<line> any lines.
func (h *handler) getLog(w http.ResponseWriter, r *http.Request) {
	id, test := r.PathValue("id"), r.PathValue("test")
	lines, ok := h.logRange(w, r, id, test)
	if !ok {
		return
	}
	data, err := h.Runs.Log(id, test)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if lines != nil {
		data = evidence.Lines(data, *lines)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(data)
}

// logRange reads the part of a log a request asks for: nil for all of it.
// It answers the request itself when it returns false.
func (h *handler) logRange(w http.ResponseWriter, r *http.Request, id, test string) (*evidence.LineRange, bool) {
	q := r.URL.Query()
	c, from, to := q.Get("case"), q.Get("from"), q.Get("to")
	switch {
	case c != "" && (from != "" || to != ""):
		writeError(w, http.StatusBadRequest, "invalid_request", "ask for a case or for lines, not both")
		return nil, false
	case c != "":
		return h.caseRange(w, id, test, c)
	case from == "" && to == "":
		return nil, true
	}
	f, errFrom := strconv.Atoi(from)
	t, errTo := strconv.Atoi(to)
	if errFrom != nil || errTo != nil || f < 1 || t < f {
		writeError(w, http.StatusBadRequest, "invalid_request", "from and to must be line numbers from 1, with from at most to")
		return nil, false
	}
	return &evidence.LineRange{From: f, To: t}, true
}

func (h *handler) caseRange(w http.ResponseWriter, id, test, index string) (*evidence.LineRange, bool) {
	n, err := strconv.Atoi(index)
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "case must be the case's index in the test's cases, from 0")
		return nil, false
	}
	c, err := h.failedCase(id, test, n)
	if err != nil {
		writeAppError(w, err)
		return nil, false
	}
	if c.Log == nil {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("case %d of %s has no lines in the log", n, test))
		return nil, false
	}
	return c.Log, true
}

// failedCase finds case n of a run's test; the error maps to not_found when
// there is none.
func (h *handler) failedCase(id, test string, n int) (evidence.Case, error) {
	run, err := h.Runs.Run(id)
	if err != nil {
		return evidence.Case{}, err
	}
	for _, t := range run.Tests {
		if t.Name != test {
			continue
		}
		if n >= len(t.Cases) {
			return evidence.Case{}, notFoundf("test %s of run %s has %d failed cases; there is no case %d", test, id, len(t.Cases), n)
		}
		return t.Cases[n], nil
	}
	return evidence.Case{}, notFoundf("run %s has no test %s", id, test)
}
