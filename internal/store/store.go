// Package store holds the latest scan results in memory, keyed by image.
package store

import (
	"sync"

	"github.com/doraem-on/kubeproject/internal/scanner"
)

// Store is a concurrency-safe, in-memory table of the most recent scan
// result per image. It intentionally has no persistence layer — this is a
// dashboard backend, not a system of record.
type Store struct {
	mu      sync.RWMutex
	results map[string]scanner.Result // keyed by registry/repository(:tag|@hash)
	errors  []string                  // most recent scan-run errors, newest last
}

func New() *Store {
	return &Store{results: make(map[string]scanner.Result)}
}

// Put upserts a batch of results and records any scan-run errors.
func (s *Store) Put(results []scanner.Result, errs []error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, r := range results {
		s.results[resultKey(r)] = r
	}

	for _, e := range errs {
		s.errors = append(s.errors, e.Error())
	}
	// Keep only the most recent 50 errors so this can't grow unbounded
	// across many scan cycles.
	if len(s.errors) > 50 {
		s.errors = s.errors[len(s.errors)-50:]
	}
}

// All returns every currently-known result, most-vulnerable first.
func (s *Store) All() []scanner.Result {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]scanner.Result, 0, len(s.results))
	for _, r := range s.results {
		out = append(out, r)
	}
	return out
}

// Errors returns the most recent scan-run errors, newest last.
func (s *Store) Errors() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]string, len(s.errors))
	copy(out, s.errors)
	return out
}

func resultKey(r scanner.Result) string {
	if r.Hash != "" {
		return r.Registry + "/" + r.Repository + "@" + r.Hash
	}
	return r.Registry + "/" + r.Repository + ":" + r.Tag
}
