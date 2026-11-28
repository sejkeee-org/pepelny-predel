package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	dotyes "github.com/sejkeee/dot-yes-framework"
)

// InternalHandler exposes only match state operations to game-control.
func (s *Server) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	metrics := dotyes.NewMetrics()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		ready := s.ready
		s.mu.Unlock()
		if !ready {
			http.Error(w, "match server unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /internal/session", s.internalSession)
	mux.HandleFunc("GET /internal/session/{ticket}", s.internalSessionStatus)
	mux.HandleFunc("DELETE /internal/session/{ticket}", s.internalSessionDelete)
	mux.HandleFunc("POST /internal/match", s.internalMatch)
	return metrics.Middleware(mux)
}

func (s *Server) authorizeInternal(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-Internal-Token") != s.cfg.InternalToken || s.cfg.InternalToken == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) internalSession(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	var input struct {
		UserID   int64  `json:"user_id"`
		Ticket   string `json:"ticket"`
		SearchID string `json:"search_id"`
		Class    int    `json:"class"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || input.UserID <= 0 ||
		len(input.Ticket) != 32 || input.SearchID == "" || input.Class < 0 || input.Class > 3 {
		http.Error(w, "invalid session", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.byUser[input.UserID]; old != nil {
		if old.MatchID != "" && s.matches[old.MatchID] != nil {
			old.LastSeen = time.Now()
			write(w, http.StatusOK, map[string]any{"ticket": old.Ticket, "status": "matched"})
			return
		}
		delete(s.sessions, old.Ticket)
	}
	sess := &Session{ID: input.UserID, Ticket: input.Ticket, SearchID: input.SearchID, Class: input.Class, LastSeen: time.Now()}
	s.sessions[sess.Ticket] = sess
	s.byUser[sess.ID] = sess
	write(w, http.StatusOK, map[string]any{"ticket": sess.Ticket, "status": "waiting"})
}

func (s *Server) internalSessionStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[r.PathValue("ticket")]
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	sess.LastSeen = time.Now()
	write(w, http.StatusOK, map[string]any{"user_id": sess.ID, "search_id": sess.SearchID,
		"match_id": sess.MatchID, "slot": sess.Slot})
}

func (s *Server) internalSessionDelete(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[r.PathValue("ticket")]; sess != nil {
		delete(s.sessions, sess.Ticket)
		if s.byUser[sess.ID] == sess {
			delete(s.byUser, sess.ID)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) internalMatch(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	var input struct {
		MatchID string  `json:"match_id"`
		Players []int64 `json:"players"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil ||
		strings.TrimSpace(input.MatchID) == "" || len(input.Players) != players {
		http.Error(w, "invalid match", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.matches[input.MatchID]
	created := m == nil
	if m == nil {
		m = NewMatch(input.MatchID, input.Players)
	}
	for slot, id := range input.Players {
		if m.UserIDs[slot] != id {
			http.Error(w, "match roster changed", http.StatusConflict)
			return
		}
		if sess := s.byUser[id]; sess != nil {
			sess.MatchID = input.MatchID
			sess.Slot = slot
			if m.Ticks == 0 {
				m.P[slot].Class = sess.Class
			}
		}
	}
	if created {
		s.matches[input.MatchID] = m
		s.queuePersistLocked(m, false)
	}
	w.WriteHeader(http.StatusNoContent)
}
