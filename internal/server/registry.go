package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

func (s *Server) Heartbeat(ctx context.Context, draining bool) error {
	s.mu.Lock()
	gameID := s.gameID
	s.mu.Unlock()
	if gameID <= 0 || s.cfg.ServerID == "" {
		return errors.New("game server is not registered")
	}
	base, err := s.base(ctx, true)
	if err != nil {
		return err
	}
	capacity := s.cfg.Capacity
	if capacity <= 0 {
		capacity = 32
	}
	body, err := json.Marshal(map[string]any{
		"internal_url": s.cfg.InternalURL, "udp_host": s.cfg.UDPHost,
		"udp_port": s.cfg.PublicUDPPort, "capacity": capacity, "draining": draining,
	})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/api/v1/internal/games/%d/servers/%s", strings.TrimRight(base, "/"), gameID, url.PathEscape(s.cfg.ServerID))
	if err = s.call(ctx, "PUT", endpoint, s.cfg.InternalToken, bytes.NewReader(body), nil); err != nil {
		return err
	}
	s.mu.Lock()
	s.ready = !draining
	s.mu.Unlock()
	return nil
}

func (s *Server) RunHeartbeat(ctx context.Context, stop func()) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
		err := s.Heartbeat(attempt, false)
		cancel()
		if err == nil {
			last = time.Now()
			continue
		}
		if time.Since(last) > 18*time.Second {
			s.mu.Lock()
			s.ready = false
			s.mu.Unlock()
			stop()
			return
		}
	}
}
