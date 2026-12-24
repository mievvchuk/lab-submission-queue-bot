package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

const readinessTimeout = 3 * time.Second

type healthStatus struct {
	Status string `json:"status"`
}

// live відповідає лише за життя процесу й не звертається до бази.
func live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthStatus{Status: "ok"})
}

func ready(check func(ctx context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := check(ctx); err != nil {
			slog.ErrorContext(ctx, "readiness check failed", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, healthStatus{Status: "unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, healthStatus{Status: "ok"})
	}
}
