package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecoverMatchAndPersistCheckpoint(t *testing.T) {
	ids := make([]int64, 16)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	original := NewMatch("match-restore", ids)
	original.Ticks = 151
	original.P[0].HP = 42
	original.P[0].Class = 3
	state, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	checkpoints, finishes := 0, 0
	dm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Token") != "internal" {
			t.Error("missing internal token")
		}
		switch {
		case r.Method == "PUT" && r.URL.Path == "/api/v1/internal/games/"+GameName:
			_, _ = w.Write([]byte(`{"id":7}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/internal/games/7/matches/active":
			_ = json.NewEncoder(w).Encode([]storedMatch{{MatchID: original.ID, GameID: 7, Players: ids, TeamSize: 2, Status: "running", StateTick: int64(original.Ticks), State: state}})
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/checkpoint"):
			var body struct {
				StateTick int64 `json:"state_tick"`
				State     Match `json:"state"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.StateTick != 151 || body.State.P[0].HP != 42 {
				t.Errorf("checkpoint: %+v %v", body, err)
			}
			checkpoints++
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/finish"):
			var body struct {
				Winner *int `json:"winner_team"`
				Draw   bool `json:"draw"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Winner == nil || *body.Winner != 3 || body.Draw {
				t.Errorf("finish: %+v %v", body, err)
			}
			finishes++
		default:
			http.NotFound(w, r)
		}
	}))
	defer dm.Close()
	s, err := New(Config{DMURL: dm.URL, InternalToken: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = s.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := s.matches[original.ID]
	if m == nil || m.Ticks != 151 || m.P[0].Class != 3 || s.byUser[1] == nil || len(s.byUser[1].Ticket) != 32 {
		t.Fatal("match was not restored")
	}
	task, err := s.makeTaskLocked(m, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.saveTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	m.Ended = time.Now()
	m.Winner = 3
	task, err = s.makeTaskLocked(m, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.saveTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if checkpoints != 1 || finishes != 1 {
		t.Fatalf("writes: checkpoint=%d finish=%d", checkpoints, finishes)
	}
}
