package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

type storedMatch struct {
	MatchID   string          `json:"match_id"`
	GameID    int64           `json:"game_id"`
	Players   []int64         `json:"players"`
	TeamSize  int             `json:"team_size"`
	Status    string          `json:"status"`
	StateTick int64           `json:"state_tick"`
	State     json.RawMessage `json:"state"`
}
type persistTask struct {
	ID         string
	ServerID   string
	GameID     int64
	Players    []int64
	Tick       int64
	State      json.RawMessage
	Finished   bool
	WinnerTeam *int
	Draw       bool
	Match      *Match
}

func newTicket() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Restore reconstructs active matches and issues fresh UDP tickets. Clients
// reauthenticate over HTTP after a game-server restart.
func (s *Server) Restore(ctx context.Context) error {
	s.mu.Lock()
	gameID := s.gameID
	s.mu.Unlock()
	if gameID <= 0 {
		return errors.New("game not registered")
	}
	base, err := s.base(ctx, true)
	if err != nil {
		return err
	}
	var records []storedMatch
	endpoint := fmt.Sprintf("%s/api/v1/internal/games/%d/matches/active", strings.TrimRight(base, "/"), gameID)
	if err = s.call(ctx, "GET", endpoint, s.cfg.InternalToken, nil, &records); err != nil {
		return err
	}
	recovered := make(map[string]*Match, len(records))
	sessions := make(map[string]*Session)
	byUser := make(map[int64]*Session)
	for _, record := range records {
		if record.GameID != gameID || len(record.Players) != players || record.TeamSize != 2 || record.MatchID == "" {
			return fmt.Errorf("invalid roster for match %s", record.MatchID)
		}
		m := NewMatch(record.MatchID, record.Players)
		if len(record.State) > 0 {
			if err = json.Unmarshal(record.State, m); err != nil {
				return fmt.Errorf("restore match %s: %w", record.MatchID, err)
			}
		}
		if m.ID != record.MatchID || int64(m.Ticks) != record.StateTick {
			return fmt.Errorf("invalid checkpoint for match %s", record.MatchID)
		}
		for i, id := range record.Players {
			if id <= 0 || m.UserIDs[i] != id {
				return fmt.Errorf("invalid checkpoint roster for match %s", record.MatchID)
			}
			ticket, e := newTicket()
			if e != nil {
				return e
			}
			p := &Session{ID: id, Ticket: ticket, MatchID: m.ID, Slot: i, Class: m.P[i].Class}
			sessions[ticket] = p
			byUser[id] = p
		}
		recovered[m.ID] = m
	}
	s.mu.Lock()
	for id, m := range recovered {
		s.matches[id] = m
	}
	for ticket, p := range sessions {
		s.sessions[ticket] = p
	}
	for id, p := range byUser {
		s.byUser[id] = p
	}
	s.ready = true
	s.mu.Unlock()
	slog.Info("restored matches", "count", len(recovered))
	return nil
}
func (s *Server) makeTaskLocked(m *Match, finish bool) (persistTask, error) {
	state, err := json.Marshal(m)
	if err != nil {
		return persistTask{}, err
	}
	task := persistTask{ID: m.ID, ServerID: s.cfg.ServerID, GameID: s.gameID, Players: append([]int64(nil), m.UserIDs[:]...), Tick: int64(m.Ticks), State: state, Finished: finish, Draw: m.Draw, Match: m}
	if finish && !m.Draw {
		winner := m.Winner
		task.WinnerTeam = &winner
	}
	return task, nil
}
func (s *Server) queuePersistLocked(m *Match, finish bool) {
	task, err := s.makeTaskLocked(m, finish)
	if err != nil {
		slog.Error("encode match checkpoint failed", "match_id", m.ID, "error", err)
		return
	}
	if s.persistQueue == nil {
		return
	}
	select {
	case s.persistQueue <- task:
		if finish {
			m.PersistPending = true
		}
	default:
		slog.Warn("match checkpoint queue full", "match_id", m.ID)
	}
}
func (s *Server) saveTask(ctx context.Context, task persistTask) error {
	base, err := s.base(ctx, true)
	if err != nil {
		return err
	}
	body := struct {
		GameID     int64           `json:"game_id"`
		ServerID   string          `json:"server_id,omitempty"`
		Players    []int64         `json:"players"`
		StateTick  int64           `json:"state_tick"`
		State      json.RawMessage `json:"state"`
		WinnerTeam *int            `json:"winner_team,omitempty"`
		Draw       bool            `json:"draw"`
	}{task.GameID, task.ServerID, task.Players, task.Tick, task.State, task.WinnerTeam, task.Draw}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(base, "/") + "/api/v1/internal/matches/" + url.PathEscape(task.ID)
	method := "PUT"
	if task.Finished {
		method = "POST"
		endpoint += "/finish"
	} else {
		endpoint += "/checkpoint"
	}
	return s.call(ctx, method, endpoint, s.cfg.InternalToken, bytes.NewReader(encoded), nil)
}
func (s *Server) RunPersistence(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-s.persistQueue:
			attempt, cancel := context.WithTimeout(ctx, 8*time.Second)
			err := s.saveTask(attempt, task)
			cancel()
			if err != nil {
				slog.Warn("save match failed", "match_id", task.ID, "tick", task.Tick, "error", err)
			}
			if task.Finished {
				s.mu.Lock()
				if s.matches[task.ID] == task.Match {
					task.Match.PersistPending = false
					if err == nil {
						task.Match.Reported = true
					} else {
						task.Match.NextReport = time.Now().Add(5 * time.Second)
					}
				}
				s.mu.Unlock()
			}
		}
	}
}

// Flush writes final checkpoints during a graceful shutdown.
func (s *Server) Flush(ctx context.Context) error {
	s.mu.Lock()
	tasks := make([]persistTask, 0, len(s.matches))
	for _, m := range s.matches {
		if !m.Done() {
			continue
		}
		task, err := s.makeTaskLocked(m, m.Done())
		if err != nil {
			s.mu.Unlock()
			return err
		}
		tasks = append(tasks, task)
	}
	s.mu.Unlock()
	var first error
	for _, task := range tasks {
		if err := s.saveTask(ctx, task); err != nil && first == nil {
			first = err
		}
	}
	return first
}
