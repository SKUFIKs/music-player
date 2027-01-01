package httpapi

import (
	"context"
	"net/http"
	"time"
)

const readinessTimeout = time.Second

type healthResponse struct {
	Status string `json:"status"`
}

func (a *api) handleLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

func (a *api) handleReady(w http.ResponseWriter, r *http.Request) {
	if a.deps.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()

	if err := a.deps.DB.Ping(ctx); err != nil || ctx.Err() != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
