package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	dotyes "github.com/sejkeee/dot-yes-framework"
)

const GameName = "pepelny-predel"

type Config struct {
	AuthURL, DMURL, InternalToken  string
	PublicUDPPort                  int
	ServerID, InternalURL, UDPHost string
	Capacity                       int
	ResolveAuth, ResolveDM         func(context.Context) (string, error)
}
type Server struct {
	cfg          Config
	http         *http.Client
	mu           sync.Mutex
	gameID       int64
	ready        bool
	sessions     map[string]*Session
	byUser       map[int64]*Session
	matches      map[string]*Match
	persistQueue chan persistTask
}
type Session struct {
	ID       int64
	Ticket   string
	SearchID string
	MatchID  string
	Slot     int
	Class    int
	LastSeen time.Time
	Addr     *net.UDPAddr
}
type matchStatus struct {
	SearchID string  `json:"search_id"`
	ServerID string  `json:"server_id"`
	Status   string  `json:"status"`
	MatchID  string  `json:"match_id"`
	Players  []int64 `json:"players"`
}

func New(cfg Config) (*Server, error) {
	c, e := dotyes.HTTPClient()
	if e != nil {
		return nil, e
	}
	return &Server{cfg: cfg, http: c, sessions: map[string]*Session{}, byUser: map[int64]*Session{}, matches: map[string]*Match{}, persistQueue: make(chan persistTask, 32)}, nil
}
func (s *Server) base(ctx context.Context, dm bool) (string, error) {
	if dm {
		if s.cfg.ResolveDM != nil {
			return s.cfg.ResolveDM(ctx)
		}
		return s.cfg.DMURL, nil
	}
	if s.cfg.ResolveAuth != nil {
		return s.cfg.ResolveAuth(ctx)
	}
	return s.cfg.AuthURL, nil
}
func (s *Server) call(ctx context.Context, method, endpoint, token string, body io.Reader, out any) error {
	req, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil {
		return e
	}
	if token != "" {
		req.Header.Set("X-Internal-Token", token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := s.http.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upstream %s returned %d", endpoint, resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	}
	return nil
}
func (s *Server) Register(ctx context.Context) error {
	base, e := s.base(ctx, true)
	if e != nil {
		return e
	}
	var game struct {
		ID int64 `json:"id"`
	}
	e = s.call(ctx, "PUT", strings.TrimRight(base, "/")+"/api/v1/internal/games/"+GameName, s.cfg.InternalToken, bytes.NewBufferString(`{"required_players":16,"team_size":2}`), &game)
	if e == nil {
		s.mu.Lock()
		s.gameID = game.ID
		s.mu.Unlock()
	}
	return e
}
func (s *Server) auth(ctx context.Context, bearer string) (int64, error) {
	if !strings.HasPrefix(bearer, "Bearer ") {
		return 0, errors.New("missing token")
	}
	base, e := s.base(ctx, false)
	if e != nil {
		return 0, e
	}
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/api/v1/auth/introspect", nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("Authorization", bearer)
	resp, e := s.http.Do(req)
	if e != nil {
		return 0, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, errors.New("invalid token")
	}
	var user struct {
		ID int64 `json:"user_id"`
	}
	e = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&user)
	if e != nil || user.ID <= 0 {
		return 0, errors.New("invalid claims")
	}
	return user.ID, nil
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	metrics := dotyes.NewMetrics()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		ready := s.ready
		s.mu.Unlock()
		if !ready {
			http.Error(w, "matchmaking unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/v1/pepelny-predel/session", s.session)
	mux.HandleFunc("POST /api/v1/pepelny-predel/auth/{action}", s.authProxy)
	mux.HandleFunc("GET /api/v1/pepelny-predel/session", s.status)
	mux.HandleFunc("DELETE /api/v1/pepelny-predel/session", s.cancel)
	return metrics.Middleware(mux)
}

func (s *Server) authProxy(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action != "login" && action != "register" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	base, err := s.base(ctx, false)
	if err != nil {
		write(w, 503, map[string]string{"error": "auth unavailable"})
		return
	}
	upstream, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/auth/"+action, http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		write(w, 500, map[string]string{"error": "request failed"})
		return
	}
	upstream.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(upstream)
	if err != nil {
		write(w, 503, map[string]string{"error": "auth unavailable"})
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 8192))
}
func write(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	id, e := s.auth(ctx, r.Header.Get("Authorization"))
	if e != nil {
		write(w, 401, map[string]string{"error": "authentication failed"})
		return
	}
	s.mu.Lock()
	gid, ready := s.gameID, s.ready
	s.mu.Unlock()
	if gid <= 0 || !ready {
		write(w, 503, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	var body struct {
		Class int `json:"class"`
	}
	if e = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); e != nil || body.Class < 0 || body.Class > 3 {
		write(w, 400, map[string]string{"error": "invalid class"})
		return
	}
	s.mu.Lock()
	if existing := s.byUser[id]; existing != nil && existing.MatchID != "" && s.matches[existing.MatchID] != nil {
		existing.LastSeen = time.Now()
		if m := s.matches[existing.MatchID]; m != nil && m.Ticks == 0 {
			m.P[existing.Slot].Class = body.Class
			existing.Class = body.Class
		}
		ticket := existing.Ticket
		s.mu.Unlock()
		write(w, 200, map[string]any{"ticket": ticket, "status": "matched"})
		return
	}
	s.mu.Unlock()
	base, e := s.base(ctx, true)
	if e != nil {
		write(w, 503, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	req, e := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/api/v1/games/%d/matchmaking/search", strings.TrimRight(base, "/"), gid), nil)
	if e != nil {
		write(w, 500, map[string]string{"error": "request failed"})
		return
	}
	req.Header.Set("Authorization", r.Header.Get("Authorization"))
	resp, e := s.http.Do(req)
	if e != nil {
		write(w, 503, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		write(w, resp.StatusCode, map[string]string{"error": "search rejected"})
		return
	}
	var st matchStatus
	if e = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&st); e != nil || st.SearchID == "" {
		write(w, 502, map[string]string{"error": "invalid matchmaking response"})
		return
	}
	s.mu.Lock()
	sess := s.byUser[id]
	if sess == nil || sess.SearchID != st.SearchID {
		if sess != nil {
			delete(s.sessions, sess.Ticket)
		}
		var b [16]byte
		if _, e = rand.Read(b[:]); e != nil {
			s.mu.Unlock()
			write(w, 500, map[string]string{"error": "ticket failed"})
			return
		}
		sess = &Session{ID: id, Ticket: hex.EncodeToString(b[:]), SearchID: st.SearchID, Class: body.Class}
		s.sessions[sess.Ticket] = sess
		s.byUser[id] = sess
	}
	sess.LastSeen = time.Now()
	ticket := sess.Ticket
	s.mu.Unlock()
	write(w, 200, map[string]any{"ticket": ticket, "status": st.Status})
}
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	sess := s.sessions[ticket]
	if sess != nil && sess.MatchID != "" && s.matches[sess.MatchID] != nil {
		sess.LastSeen = time.Now()
		matchID, slot := sess.MatchID, sess.Slot
		s.mu.Unlock()
		s.writeMatched(w, matchID, slot)
		return
	}
	s.mu.Unlock()
	if sess == nil {
		write(w, 401, map[string]string{"error": "invalid ticket"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	base, e := s.base(ctx, true)
	if e != nil {
		write(w, 503, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	var st matchStatus
	e = s.call(ctx, "GET", strings.TrimRight(base, "/")+"/api/v1/matchmaking/"+url.PathEscape(sess.SearchID), s.cfg.InternalToken, nil, &st)
	if e != nil {
		write(w, 503, map[string]string{"error": "search unavailable"})
		return
	}
	if st.Status == "matched" && len(st.Players) == 16 {
		s.mu.Lock()
		m := s.matches[st.MatchID]
		created := m == nil
		if m == nil {
			m = NewMatch(st.MatchID, st.Players)
			s.matches[st.MatchID] = m
		}
		for i, id := range st.Players {
			if p := s.byUser[id]; p != nil {
				p.MatchID = st.MatchID
				p.Slot = i
				m.P[i].Class = p.Class
			}
		}
		if created {
			s.queuePersistLocked(m, false)
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	sess.LastSeen = time.Now()
	slot := sess.Slot
	s.mu.Unlock()
	if st.Status == "matched" {
		s.writeMatched(w, st.MatchID, slot)
		return
	}
	write(w, 200, map[string]any{"status": st.Status})
}
func (s *Server) writeMatched(w http.ResponseWriter, matchID string, slot int) {
	port := s.cfg.PublicUDPPort
	if port == 0 {
		port = 8091
	}
	write(w, 200, map[string]any{"status": "matched", "match_id": matchID, "slot": slot, "team": slot / 2, "udp_port": port})
}
func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	sess := s.sessions[ticket]
	if sess != nil {
		delete(s.sessions, ticket)
		delete(s.byUser, sess.ID)
	}
	s.mu.Unlock()
	if sess == nil {
		w.WriteHeader(204)
		return
	}
	if sess.MatchID == "" {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if base, e := s.base(ctx, true); e == nil {
			_ = s.call(ctx, "DELETE", strings.TrimRight(base, "/")+"/api/v1/matchmaking/"+url.PathEscape(sess.SearchID), s.cfg.InternalToken, nil, nil)
		}
	}
	w.WriteHeader(204)
}
func (s *Server) RunUDP(ctx context.Context, address string) error {
	addr, e := net.ResolveUDPAddr("udp", address)
	if e != nil {
		return e
	}
	conn, e := net.ListenUDP("udp", addr)
	if e != nil {
		return e
	}
	defer conn.Close()
	return s.serveUDP(ctx, conn)
}

func (s *Server) serveUDP(ctx context.Context, conn *net.UDPConn) error {
	go s.tick(ctx, conn)
	buf := make([]byte, 256)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		n, remote, e := conn.ReadFromUDP(buf)
		if ne, ok := e.(net.Error); ok && ne.Timeout() {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		if e != nil {
			return e
		}
		if n == 8 && bytes.Equal(buf[:8], []byte("PPING001")) {
			_, _ = conn.WriteToUDP([]byte("PPONG001"), remote)
			continue
		}
		if n < 25 || buf[0] != 1 {
			continue
		}
		ticket := hex.EncodeToString(buf[1:17])
		s.mu.Lock()
		sess := s.sessions[ticket]
		if sess != nil && sess.MatchID != "" {
			sess.Addr = remote
			sess.LastSeen = time.Now()
			if m := s.matches[sess.MatchID]; m != nil {
				m.Input(sess.Slot, buf[17:n])
			}
		}
		s.mu.Unlock()
	}
}
func (s *Server) tick(ctx context.Context, conn *net.UDPConn) {
	t := time.NewTicker(time.Second / tickRate)
	defer t.Stop()
	count := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		for id, m := range s.matches {
			s.expireInputs(m, id, time.Now())
			m.Step()
			if m.Done() {
				if !m.Reported && !m.PersistPending && time.Now().After(m.NextReport) {
					s.queuePersistLocked(m, true)
				}
			}
			if count%2 == 0 {
				for _, p := range s.sessions {
					if p.MatchID != id || p.Addr == nil || time.Since(p.LastSeen) > 20*time.Second {
						continue
					}
					packet := m.Snapshot(p.Slot)
					_, _ = conn.WriteToUDP(packet, p.Addr)
				}
			}
			if m.Done() && m.Reported && time.Since(m.Ended) > time.Minute {
				delete(s.matches, id)
				for ticket, p := range s.sessions {
					if p.MatchID == id {
						delete(s.sessions, ticket)
						if s.byUser[p.ID] == p {
							delete(s.byUser, p.ID)
						}
					}
				}
			}
		}
		s.mu.Unlock()
		count++
	}
}
func (s *Server) expireInputs(m *Match, id string, now time.Time) {
	for _, p := range s.sessions {
		if p.MatchID == id && now.Sub(p.LastSeen) > 500*time.Millisecond {
			player := &m.P[p.Slot]
			player.MoveX = 0
			player.MoveZ = 0
			player.Buttons = 0
			player.Revive = 0
		}
	}
}
func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
