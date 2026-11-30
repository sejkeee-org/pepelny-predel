package server

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"testing"
	"time"
)

func TestUDPInputAndAuthoritativeSnapshot(t *testing.T) {
	m := fixture()
	m.Ticks = 23 * tickRate
	ticket := "00112233445566778899aabbccddeeff"
	s := &Server{sessions: map[string]*Session{ticket: {Ticket: ticket, MatchID: "test", Slot: 0}}, matches: map[string]*Match{"test": m}}
	listener, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.serveUDP(ctx, listener) }()
	remote, e := net.ResolveUDPAddr("udp", listener.LocalAddr().String())
	if e != nil {
		t.Fatal(e)
	}
	client, e := net.DialUDP("udp", nil, remote)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	gotPong := false
	for attempt := 0; attempt < 10; attempt++ {
		_, _ = client.Write([]byte("PPING001"))
		_ = client.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
		var reply [8]byte
		n, err := client.Read(reply[:])
		if err == nil && n == 8 && string(reply[:]) == "PPONG001" {
			gotPong = true
			break
		}
	}
	if !gotPong {
		select {
		case err := <-done:
			t.Fatalf("UDP server stopped before health reply: %v", err)
		default:
			t.Fatal("UDP health reply missing")
		}
	}
	raw, _ := hex.DecodeString(ticket)
	packet := make([]byte, 30)
	packet[0] = 1
	copy(packet[1:], raw)
	binary.LittleEndian.PutUint16(packet[17:], 42)
	packet[19] = 127
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, _ = client.Write(packet)
		_ = client.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
		reply := make([]byte, 512)
		n, err := client.Read(reply)
		if err == nil {
			if n < 224 || reply[0] != 2 || binary.LittleEndian.Uint16(reply[5:]) != 42 {
				t.Fatalf("invalid snapshot: len=%d", n)
			}
			s.mu.Lock()
			position := m.P[0].X
			s.mu.Unlock()
			if position <= 0 {
				t.Fatal("input not simulated")
			}
			return
		}
	}
	t.Fatal("no UDP snapshot")
}
