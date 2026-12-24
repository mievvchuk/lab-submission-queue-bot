package api

import "net/http"

type Dependencies struct {
	Database Pinger
}

func NewRouter(deps Dependencies) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health/live", live)
	mux.HandleFunc("GET /api/health/ready", ready(deps.Database))
	return mux
}
