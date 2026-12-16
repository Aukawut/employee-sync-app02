// Package api exposes health and manual-trigger endpoints.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"employee-sync/internal/syncer"
)

// Runner is what the API drives (implemented by *syncer.Syncer).
type Runner interface {
	Run(ctx context.Context, trigger string, dryRun bool) (*syncer.Report, error)
	Last() *syncer.Report
	Running() bool
}

// Handler returns the HTTP routes.
// nextRun may be nil.
func Handler(r Runner, apiKey string, nextRun func() time.Time) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		resp := map[string]any{"status": "ok", "running": r.Running()}
		if nextRun != nil {
			resp["next_run"] = nextRun()
		}
		if last := r.Last(); last != nil {
			resp["last_run"] = map[string]any{"start": last.Start, "ok": last.OK(), "summary": last.Summary()}
		}
		writeJSON(w, http.StatusOK, resp)
	})

	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			got := req.Header.Get("X-API-Key")
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(apiKey)) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or missing X-API-Key"})
				return
			}
			h(w, req)
		}
	}

	mux.HandleFunc("POST /api/sync", auth(func(w http.ResponseWriter, req *http.Request) {
		dry, _ := strconv.ParseBool(req.URL.Query().Get("dry_run"))
		// Detached from the request: a client disconnect must not abort a
		// sync half way through.
		rep, err := r.Run(context.Background(), "api", dry)
		if errors.Is(err, syncer.ErrBusy) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		status := http.StatusOK
		if rep.Err != "" {
			status = http.StatusInternalServerError
		}
		writeJSON(w, status, rep)
	}))

	mux.HandleFunc("GET /api/sync/last", auth(func(w http.ResponseWriter, _ *http.Request) {
		last := r.Last()
		if last == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no sync has run since the service started"})
			return
		}
		writeJSON(w, http.StatusOK, last)
	}))

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
