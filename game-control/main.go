package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	dotyes "github.com/sejkeee/dot-yes-framework"
)

func main() {
	if err := run(); err != nil {
		slog.Error("game control stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = ".run/config.yaml"
	}
	entries, err := dotyes.Load(path)
	if err != nil {
		return err
	}
	get := func(key, fallback string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		if entry, ok := entries[fallback]; ok {
			return entry.Value
		}
		return ""
	}
	addr := get("HTTP_ADDR", "http_addr")
	token := os.Getenv("INTERNAL_TOKEN")
	if token == "" {
		return errors.New("INTERNAL_TOKEN required")
	}
	serverURL := os.Getenv("GAME_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://127.0.0.1:8092"
	}
	udpPort := 8091
	if value := os.Getenv("PUBLIC_UDP_PORT"); value != "" {
		udpPort, err = strconv.Atoi(value)
		if err != nil || udpPort < 1 || udpPort > 65535 {
			return errors.New("invalid PUBLIC_UDP_PORT")
		}
	}
	control, err := newControl(get("NEGOTIATION_URL", "negotiation_url"),
		get("DUNGEON_MASTER_URL", "dungeon_master_url"), serverURL, token, udpPort)
	if err != nil {
		return err
	}
	var framework *dotyes.Client
	if citadel := os.Getenv("CITADEL_INSTANCES"); citadel != "" {
		framework, err = dotyes.New("pepelny-predel", citadel, path)
		if err != nil {
			return err
		}
		control.resolveAuth = func(ctx context.Context) (string, error) {
			return framework.Discover(ctx, entries["auth_service"].Value)
		}
		control.resolveDM = func(ctx context.Context) (string, error) {
			return framework.Discover(ctx, entries["matchmaking_service"].Value)
		}
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: control.handler(), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(listener) }()
	go func() {
		for ctx.Err() == nil {
			attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := control.register(attempt)
			cancel()
			if err == nil {
				return
			}
			slog.Warn("game registration failed", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
	if framework != nil {
		host := os.Getenv("DEPLOY_IP")
		if host == "" {
			host = "localhost"
		}
		port := os.Getenv("PUBLIC_PORT")
		if port == "" {
			_, port, _ = net.SplitHostPort(addr)
		}
		advertise := net.JoinHostPort(host, port)
		if err := framework.Register(ctx, "pepelny-predel", advertise); err != nil {
			return err
		}
		go framework.KeepAlive(ctx, "pepelny-predel", advertise, func() time.Duration { return 30 * time.Second })
		if err := framework.Sync(ctx); err != nil {
			slog.Warn("config sync failed", "error", err)
		}
		go framework.Watch(ctx, 5*time.Second)
	}
	select {
	case <-ctx.Done():
	case err = <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}
