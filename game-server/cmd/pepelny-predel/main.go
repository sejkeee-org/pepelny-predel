package main

import (
	"context"
	"errors"
	"fmt"
	dotyes "github.com/sejkeee/dot-yes-framework"
	"github.com/sejkeee/pepelny-predel/internal/server"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if e := run(); e != nil {
		slog.Error("server stopped", "error", e)
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = ".run/config.yaml"
	}
	entries, e := dotyes.Load(path)
	if e != nil {
		return e
	}
	get := func(key string) string {
		if v, ok := entries[key]; ok {
			return v.Value
		}
		return ""
	}
	httpAddr, udpAddr := get("http_addr"), get("udp_addr")
	authURL, dmURL := get("negotiation_url"), get("dungeon_master_url")
	if v := os.Getenv("HTTP_ADDR"); v != "" {
		httpAddr = v
	}
	if v := os.Getenv("UDP_ADDR"); v != "" {
		udpAddr = v
	}
	if v := os.Getenv("NEGOTIATION_URL"); v != "" {
		authURL = v
	}
	if v := os.Getenv("DUNGEON_MASTER_URL"); v != "" {
		dmURL = v
	}
	token := os.Getenv("INTERNAL_TOKEN")
	if token == "" {
		return errors.New("INTERNAL_TOKEN required")
	}
	cfg := server.Config{AuthURL: authURL, DMURL: dmURL, InternalToken: token}
	if v := os.Getenv("PUBLIC_UDP_PORT"); v != "" {
		if _, e = fmt.Sscanf(v, "%d", &cfg.PublicUDPPort); e != nil || cfg.PublicUDPPort < 1 || cfg.PublicUDPPort > 65535 {
			return errors.New("invalid PUBLIC_UDP_PORT")
		}
	}
	var framework *dotyes.Client
	if citadel := os.Getenv("CITADEL_INSTANCES"); citadel != "" {
		framework, e = dotyes.New(server.GameName, citadel, path)
		if e != nil {
			return e
		}
		cfg.ResolveAuth = func(ctx context.Context) (string, error) { return framework.Discover(ctx, get("auth_service")) }
		cfg.ResolveDM = func(ctx context.Context) (string, error) { return framework.Discover(ctx, get("matchmaking_service")) }
	}
	game, e := server.New(cfg)
	if e != nil {
		return e
	}
	go game.RunPersistence(ctx)
	go func() {
		for ctx.Err() == nil {
			attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
			e := game.Register(attempt)
			if e == nil {
				e = game.Restore(attempt)
			}
			cancel()
			if e == nil {
				return
			}
			slog.Warn("registration failed", "error", e)
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
	listener, e := net.Listen("tcp", httpAddr)
	if e != nil {
		return e
	}
	srv := &http.Server{Handler: game.InternalHandler(), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 2)
	go func() { errCh <- srv.Serve(listener) }()
	go func() { errCh <- game.RunUDP(ctx, udpAddr) }()
	if framework != nil {
		host := os.Getenv("DEPLOY_IP")
		if host == "" {
			host = "localhost"
		}
		port := os.Getenv("PUBLIC_PORT")
		if port == "" {
			_, port, _ = net.SplitHostPort(httpAddr)
		}
		advertise := net.JoinHostPort(host, port)
		if e = framework.Register(ctx, server.GameName+"-match", advertise); e != nil {
			return e
		}
		ttl := func() time.Duration {
			v := framework.Duration("discovery_ttl")
			if v > 0 {
				return v
			}
			return 30 * time.Second
		}
		go framework.KeepAlive(ctx, server.GameName+"-match", advertise, ttl)
		if e = framework.Sync(ctx); e != nil {
			slog.Warn("config sync failed", "error", e)
		}
		go framework.Watch(ctx, 5*time.Second)
	}
	slog.Info("pepelny predel started", "http", httpAddr, "udp", udpAddr)
	select {
	case <-ctx.Done():
	case e = <-errCh:
		if e != nil && !errors.Is(e, http.ErrServerClosed) {
			stop()
			return fmt.Errorf("serve: %w", e)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := game.Flush(shutdown); err != nil {
		slog.Warn("final match checkpoint failed", "error", err)
	}
	return srv.Shutdown(shutdown)
}
