package api

import "net/http"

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
