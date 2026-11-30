package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	dotyes "github.com/sejkeee/dot-yes-framework"
)

type control struct {
	client      *http.Client
	authURL     string
	dmURL       string
	serverURL   string
	token       string
	udpPort     int
	resolveAuth func(context.Context) (string, error)
	resolveDM   func(context.Context) (string, error)
	mu          sync.RWMutex
	gameID      int64
}

func (c *control) authBase(ctx context.Context) (string, error) {
	if c.resolveAuth != nil {
		base, err := c.resolveAuth(ctx)
		if err == nil && base != "" {
			return base, nil
		}
	}
	if c.authURL != "" {
		return c.authURL, nil
	}
	return "", errors.New("authentication unavailable")
}

func (c *control) authBases(ctx context.Context) ([]string, error) {
	discovered, err := c.authBase(ctx)
	if err != nil {
		return nil, err
	}
	if c.authURL != "" && c.authURL != discovered {
		return []string{c.authURL, discovered}, nil
	}
	return []string{discovered}, nil
}

func (c *control) dmBase(ctx context.Context) (string, error) {
	if c.resolveDM != nil {
		return c.resolveDM(ctx)
	}
	return c.dmURL, nil
}

func newControl(authURL, dmURL, serverURL, token string, udpPort int) (*control, error) {
	client, err := dotyes.HTTPClient()
	if err != nil {
		return nil, err
	}
	return &control{client: client, authURL: strings.TrimRight(authURL, "/"),
		dmURL: strings.TrimRight(dmURL, "/"), serverURL: strings.TrimRight(serverURL, "/"),
		token: token, udpPort: udpPort}, nil
}

func (c *control) request(ctx context.Context, method, endpoint, bearer string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", bearer)
	}
	if strings.Contains(endpoint, "/internal/") || strings.Contains(endpoint, "/api/v1/matchmaking/") {
		req.Header.Set("X-Internal-Token", c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (c *control) register(ctx context.Context) error {
	base, err := c.dmBase(ctx)
	if err != nil {
		return err
	}
	var game struct {
		ID int64 `json:"id"`
	}
	status, err := c.request(ctx, http.MethodPut, strings.TrimRight(base, "/")+"/api/v1/internal/games/pepelny-predel", "",
		map[string]int{"required_players": 16, "team_size": 2}, &game)
	if err != nil || status != http.StatusOK || game.ID <= 0 {
		return fmt.Errorf("register game: status=%d: %w", status, err)
	}
	c.mu.Lock()
	c.gameID = game.ID
	c.mu.Unlock()
	return nil
}

func (c *control) handler() http.Handler {
	mux := http.NewServeMux()
	metrics := dotyes.NewMetrics()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		c.mu.RLock()
		ready := c.gameID > 0
		c.mu.RUnlock()
		if ready {
			base, err := c.dmBase(r.Context())
			if err != nil {
				ready = false
			} else {
				var servers []gameServer
				status, e := c.request(r.Context(), http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/internal/games/"+strconv.FormatInt(c.gameID, 10)+"/servers", "", nil, &servers)
				ready = e == nil && status == http.StatusOK && len(servers) > 0
			}
		}
		if !ready {
			http.Error(w, "game unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/pepelny-predel/auth/{action}", c.authProxy)
	mux.HandleFunc("POST /api/v1/pepelny-predel/session", c.createSession)
	mux.HandleFunc("GET /api/v1/pepelny-predel/session", c.status)
	mux.HandleFunc("DELETE /api/v1/pepelny-predel/session", c.cancel)
	return metrics.Middleware(mux)
}

func (c *control) authProxy(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action != "login" && action != "register" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	bases, err := c.authBases(ctx)
	if err != nil {
		http.Error(w, "authentication unavailable", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	for index, base := range bases {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/auth/"+action, bytes.NewReader(body))
		if e != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, e := c.client.Do(req)
		if e != nil {
			continue
		}
		if resp.StatusCode >= 500 && index+1 < len(bases) {
			resp.Body.Close()
			continue
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 8192))
		return
	}
	http.Error(w, "authentication unavailable", http.StatusServiceUnavailable)
}

func (c *control) authenticate(ctx context.Context, bearer string) (int64, error) {
	if !strings.HasPrefix(bearer, "Bearer ") {
		return 0, errors.New("missing bearer")
	}
	bases, err := c.authBases(ctx)
	if err != nil {
		return 0, err
	}
	var user struct {
		ID int64 `json:"user_id"`
	}
	for index, base := range bases {
		status, e := c.request(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/auth/introspect", bearer, nil, &user)
		if (e != nil || status >= 500) && index+1 < len(bases) {
			continue
		}
		if e == nil && status == http.StatusOK && user.ID > 0 {
			return user.ID, nil
		}
		break
	}
	return 0, errors.New("invalid bearer")
}

type sessionState struct {
	UserID   int64  `json:"user_id"`
	SearchID string `json:"search_id"`
	MatchID  string `json:"match_id"`
	Slot     int    `json:"slot"`
}

type matchState struct {
	SearchID string  `json:"search_id"`
	Status   string  `json:"status"`
	MatchID  string  `json:"match_id"`
	ServerID string  `json:"server_id"`
	Team     int     `json:"team"`
	Slot     int     `json:"slot"`
	Players  []int64 `json:"players"`
}

type gameServer struct {
	ID          string `json:"id"`
	InternalURL string `json:"internal_url"`
	UDPHost     string `json:"udp_host"`
	UDPPort     int    `json:"udp_port"`
}

func (c *control) server(ctx context.Context, id string) (gameServer, error) {
	base, err := c.dmBase(ctx)
	if err != nil {
		return gameServer{}, err
	}
	var result gameServer
	code, err := c.request(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/internal/servers/"+url.PathEscape(id), "", nil, &result)
	if err != nil {
		return gameServer{}, err
	}
	if code != http.StatusOK || result.ID != id || result.InternalURL == "" || result.UDPHost == "" || result.UDPPort <= 0 {
		return gameServer{}, errors.New("match server unavailable")
	}
	return result, nil
}

func (c *control) createSession(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	userID, err := c.authenticate(ctx, r.Header.Get("Authorization"))
	if err != nil {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "authentication failed"})
		return
	}
	var input struct {
		Class int    `json:"class"`
		Mode  string `json:"mode"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil || input.Class < 0 || input.Class > 3 || (input.Mode != "" && input.Mode != "pvp" && input.Mode != "bots") {
		respond(w, http.StatusBadRequest, map[string]string{"error": "invalid class or mode"})
		return
	}
	c.mu.RLock()
	gameID := c.gameID
	c.mu.RUnlock()
	if gameID == 0 {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	dmBase, err := c.dmBase(ctx)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "matchmaking unavailable"})
		return
	}
	var search matchState
	endpoint := strings.TrimRight(dmBase, "/") + "/api/v1/games/" + strconv.FormatInt(gameID, 10) + "/matchmaking/search"
	bearer := r.Header.Get("Authorization")
	var body any
	if input.Mode == "bots" {
		endpoint = strings.TrimRight(dmBase, "/") + "/api/v1/internal/games/" + strconv.FormatInt(gameID, 10) + "/bot-matches"
		bearer = ""
		body = map[string]int64{"user_id": userID}
	}
	status, err := c.request(ctx, http.MethodPost, endpoint, bearer, body, &search)
	if err != nil || status != http.StatusOK || search.SearchID == "" {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "search unavailable"})
		return
	}
	respond(w, http.StatusOK, map[string]any{"ticket": search.SearchID, "status": search.Status})
}

func (c *control) status(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(ticket) != 32 {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "invalid ticket"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	dmBase, err := c.dmBase(ctx)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "search unavailable"})
		return
	}
	var match matchState
	code, err := c.request(ctx, http.MethodGet, strings.TrimRight(dmBase, "/")+"/api/v1/matchmaking/"+url.PathEscape(ticket), "", nil, &match)
	if code == http.StatusNotFound {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "invalid ticket"})
		return
	}
	if err != nil || code != http.StatusOK {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "search unavailable"})
		return
	}
	if match.Status != "matched" {
		respond(w, http.StatusOK, map[string]string{"status": match.Status})
		return
	}
	if len(match.Players) != 16 || match.MatchID == "" || match.ServerID == "" || match.Team < 0 || match.Team > 7 || match.Slot < 0 || match.Slot > 1 {
		respond(w, http.StatusBadGateway, map[string]string{"error": "invalid match"})
		return
	}
	server, err := c.server(ctx, match.ServerID)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "match server unavailable"})
		return
	}
	slot := match.Team*2 + match.Slot
	class, _ := strconv.Atoi(r.URL.Query().Get("class"))
	if class < 0 || class > 3 {
		class = 0
	}
	code, err = c.request(ctx, http.MethodPost, server.InternalURL+"/internal/session", "",
		map[string]any{"user_id": match.Players[slot], "ticket": ticket, "search_id": ticket, "class": class}, nil)
	if err != nil || code != http.StatusOK {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "match server unavailable"})
		return
	}
	code, err = c.request(ctx, http.MethodPost, server.InternalURL+"/internal/match", "",
		map[string]any{"match_id": match.MatchID, "players": match.Players}, nil)
	if err != nil || code != http.StatusNoContent {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "match server unavailable"})
		return
	}
	c.matched(w, match.MatchID, slot, server)
}

func (c *control) matched(w http.ResponseWriter, matchID string, slot int, server gameServer) {
	respond(w, http.StatusOK, map[string]any{"status": "matched", "match_id": matchID,
		"slot": slot, "team": slot / 2, "udp_host": server.UDPHost, "udp_port": server.UDPPort})
}

func (c *control) cancel(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if base, err := c.dmBase(ctx); err == nil {
		_, _ = c.request(ctx, http.MethodDelete, strings.TrimRight(base, "/")+"/api/v1/matchmaking/"+url.PathEscape(ticket), "", nil, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}

func respond(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
