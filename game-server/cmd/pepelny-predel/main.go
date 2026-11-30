package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	dotyes "github.com/sejkeee/dot-yes-framework"
	"github.com/sejkeee/pepelny-predel/internal/server"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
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
	var serverID [4]byte
	if _, e = rand.Read(serverID[:]); e != nil {
		return e
	}
	cfg.ServerID = hex.EncodeToString(serverID[:])
	cfg.UDPHost = os.Getenv("PUBLIC_UDP_HOST")
	if cfg.UDPHost == "" {
		cfg.UDPHost = os.Getenv("NODE_IP")
	}
	if cfg.UDPHost == "" {
		cfg.UDPHost = "127.0.0.1"
	}
	cfg.Capacity = 4
	if value := os.Getenv("MATCH_CAPACITY"); value != "" {
		cfg.Capacity, e = strconv.Atoi(value)
		if e != nil || cfg.Capacity < 1 || cfg.Capacity > 1000 {
			return errors.New("invalid MATCH_CAPACITY")
		}
	}
	_, httpPort, splitErr := net.SplitHostPort(httpAddr)
	if splitErr != nil {
		return splitErr
	}
	internalHost := os.Getenv("DEPLOY_IP")
	if internalHost == "" {
		internalHost = "127.0.0.1"
	}
	cfg.InternalURL = "http://" + net.JoinHostPort(internalHost, httpPort)
	cfg.PublicUDPPort = 8091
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
				e = game.Heartbeat(attempt, false)
			}
			cancel()
			if e == nil {
				go game.RunHeartbeat(ctx, stop)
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
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = game.Heartbeat(shutdown, true)
	if err := game.Flush(shutdown); err != nil {
		slog.Warn("final match checkpoint failed", "error", err)
	}
	return srv.Shutdown(shutdown)
}
