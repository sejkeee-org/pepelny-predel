package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sejkeee/pepelny-predel/internal/server"
)

func TestControlCreatesMatchOnDedicatedServer(t *testing.T) {
	matchServer, err := server.New(server.Config{InternalToken: "test-internal-token"})
	if err != nil {
		t.Fatal(err)
	}
	matchHTTP := httptest.NewServer(matchServer.InternalHandler())
	defer matchHTTP.Close()
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Errorf("unexpected bearer: %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"user_id":1}`))
	}))
	defer auth.Close()
	dm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/internal/games/pepelny-predel":
			_, _ = w.Write([]byte(`{"id":42}`))
		case "/api/v1/games/42/matchmaking/search":
			_, _ = w.Write([]byte(`{"search_id":"0123456789abcdef0123456789abcdef","status":"waiting"}`))
		case "/api/v1/matchmaking/0123456789abcdef0123456789abcdef":
			_, _ = w.Write([]byte(`{"status":"matched","match_id":"match-1","server_id":"abcd1234","team":0,"slot":0,"players":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}`))
		case "/api/v1/internal/servers/abcd1234":
			_, _ = w.Write([]byte(fmt.Sprintf(`{"id":"abcd1234","internal_url":%q,"udp_host":"127.0.0.1","udp_port":30091}`, matchHTTP.URL)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer dm.Close()
	control, err := newControl(auth.URL, dm.URL, matchHTTP.URL, "test-internal-token", 30091)
	if err != nil {
		t.Fatal(err)
	}
	if err := control.register(context.Background()); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/pepelny-predel/session", bytes.NewBufferString(`{"class":2}`))
	request.Header.Set("Authorization", "Bearer access-token")
	created := httptest.NewRecorder()
	control.handler().ServeHTTP(created, request)
	if created.Code != http.StatusOK {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var session struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &session); err != nil || session.Ticket != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("ticket: %q, %v", session.Ticket, err)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/pepelny-predel/session?class=2", nil)
	request.Header.Set("Authorization", "Bearer "+session.Ticket)
	matched := httptest.NewRecorder()
	control.handler().ServeHTTP(matched, request)
	if matched.Code != http.StatusOK || !bytes.Contains(matched.Body.Bytes(), []byte(`"match_id":"match-1"`)) || !bytes.Contains(matched.Body.Bytes(), []byte(`"udp_host":"127.0.0.1"`)) {
		t.Fatalf("status: %d %s", matched.Code, matched.Body.String())
	}
	internal := httptest.NewRequest(http.MethodGet, "/internal/session/"+session.Ticket, nil)
	internal.Header.Set("X-Internal-Token", "test-internal-token")
	stored := httptest.NewRecorder()
	matchServer.InternalHandler().ServeHTTP(stored, internal)
	if stored.Code != http.StatusOK || !bytes.Contains(stored.Body.Bytes(), []byte(`"match_id":"match-1"`)) {
		t.Fatalf("match server state: %d %s", stored.Code, stored.Body.String())
	}
}
