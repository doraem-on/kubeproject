// Package api exposes the aggregated scan results over HTTP, and serves the
// static dashboard.
package api

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/doraem-on/kubeproject/internal/store"
)

// Server is the HTTP server for the REST API and static dashboard.
type Server struct {
	store   *store.Store
	webRoot string
}

func New(s *store.Store, webRoot string) *Server {
	return &Server{store: s, webRoot: webRoot}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/results", s.handleResults)
	mux.HandleFunc("GET /api/v1/errors", s.handleErrors)
	mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)
	mux.Handle("/", http.FileServer(http.Dir(s.webRoot)))
	return mux
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	results := s.store.All()

	// Worst-first: most critical CVEs surface at the top of the dashboard.
	sort.Slice(results, func(i, j int) bool {
		if results[i].Critical != results[j].Critical {
			return results[i].Critical > results[j].Critical
		}
		return results[i].High > results[j].High
	})

	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleErrors(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Errors())
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
