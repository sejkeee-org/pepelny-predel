package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSixteenAuthenticatedPlayersFormEightDuos(t *testing.T) {
	var mu sync.Mutex
	ids := make([]int64, 0, 16)
	searches := map[string]int64{}
	dm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "PUT" && r.URL.Path == "/api/v1/internal/games/"+GameName:
			if r.Header.Get("X-Internal-Token") != "internal" {
				t.Error("missing internal token")
			}
			var cfg struct {
				Required int `json:"required_players"`
				Team     int `json:"team_size"`
			}
			var raw map[string]int
			_ = json.NewDecoder(r.Body).Decode(&raw)
			cfg.Required = raw["required_players"]
			cfg.Team = raw["team_size"]
			if cfg.Required != 16 || cfg.Team != 2 {
				t.Errorf("wrong matchmaking config: %+v", raw)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7})
		case r.Method == "GET" && r.URL.Path == "/api/v1/internal/games/7/matches/active":
			if r.Header.Get("X-Internal-Token") != "internal" {
				t.Error("missing internal token")
			}
			_, _ = w.Write([]byte("[]"))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/matchmaking/search"):
			id, e := strconv.ParseInt(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), 10, 64)
			if e != nil {
				t.Error(e)
			}
			search := fmt.Sprintf("search-%d", id)
			searches[search] = id
			ids = append(ids, id)
			_ = json.NewEncoder(w).Encode(map[string]any{"search_id": search, "status": "waiting"})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/v1/matchmaking/"):
			search := strings.TrimPrefix(r.URL.Path, "/api/v1/matchmaking/")
			if searches[search] == 0 {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"search_id": search, "status": "matched", "match_id": "match-1", "players": ids})
		default:
			http.NotFound(w, r)
		}
	}))
	defer dm.Close()
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, e := strconv.ParseInt(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), 10, 64)
		if e != nil {
			http.Error(w, "invalid", 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"user_id": id})
	}))
	defer auth.Close()
	s, e := New(Config{AuthURL: auth.URL, DMURL: dm.URL, InternalToken: "internal"})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Register(context.Background()); e != nil {
		t.Fatal(e)
	}
	if e = s.Restore(context.Background()); e != nil {
		t.Fatal(e)
	}
	var tickets []string
	for i := 1; i <= 16; i++ {
		req := httptest.NewRequest("POST", "/api/v1/pepelny-predel/session", strings.NewReader(`{"class":2}`))
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %d", i))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("player %d search: %d %s", i, rec.Code, rec.Body.String())
		}
		var result struct {
			Ticket string `json:"ticket"`
		}
		if e = json.Unmarshal(rec.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		tickets = append(tickets, result.Ticket)
	}
	for i, ticket := range tickets {
		req := httptest.NewRequest("GET", "/api/v1/pepelny-predel/session", nil)
		req.Header.Set("Authorization", "Bearer "+ticket)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("player %d status: %d %s", i, rec.Code, rec.Body.String())
		}
		var result struct {
			Status string `json:"status"`
			Slot   int    `json:"slot"`
			Team   int    `json:"team"`
		}
		if e = json.Unmarshal(rec.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		if result.Status != "matched" || result.Slot != i || result.Team != i/2 {
			t.Fatalf("player %d: %+v", i, result)
		}
	}
	s.mu.Lock()
	match := s.matches["match-1"]
	s.mu.Unlock()
	if match == nil || match.P[0].Class != 2 || match.P[15].Class != 2 {
		t.Fatal("match or class assignment missing")
	}
	reconnect := httptest.NewRequest("POST", "/api/v1/pepelny-predel/session", strings.NewReader(`{"class":0}`))
	reconnect.Header.Set("Authorization", "Bearer 1")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, reconnect)
	var resumed struct {
		Ticket string `json:"ticket"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resumed)
	if rec.Code != 200 || resumed.Ticket != tickets[0] || len(ids) != 16 {
		t.Fatal("reconnect entered queue again")
	}
}

func TestDisconnectedPlayerStopsMovingAndReviving(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.MoveX = 1
	p.Buttons = interact
	p.Revive = 3
	now := time.Now()
	s := &Server{sessions: map[string]*Session{"ticket": {MatchID: "test", Slot: 0, LastSeen: now.Add(-time.Second)}}}
	s.expireInputs(m, "test", now)
	if p.MoveX != 0 || p.Buttons != 0 || p.Revive != 0 {
		t.Fatal("stale input remained active")
	}
}
