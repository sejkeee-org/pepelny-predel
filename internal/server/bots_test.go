package server

import "testing"

func TestBotMatchUsesOrdinaryCombat(t *testing.T) {
	ids := make([]int64, players)
	ids[0] = 101
	for i := 1; i < players; i++ {
		ids[i] = -int64(i)
	}
	m := NewMatch("bots", ids)
	m.Loot = nil
	for i := 3; i < players; i++ {
		m.P[i].Dead = true
	}
	m.P[0].X = -10
	m.P[1].X = 0
	m.P[2].X = 5
	m.P[0].Z, m.P[1].Z, m.P[2].Z = 0, 0, 0
	m.Ticks = 23*tickRate + (botUpdateInterval-23*tickRate%botUpdateInterval)%botUpdateInterval - 1
	m.Step()
	if m.P[0].HP != 100 || m.P[1].HP >= 100 || m.P[2].HP >= 100 {
		t.Fatalf("bots did not fight under match rules: human=%v ally=%v enemy=%v", m.P[0].HP, m.P[1].HP, m.P[2].HP)
	}
	if m.P[1].Input != 0 || m.P[2].Input != 0 {
		t.Fatal("server bots must not impersonate UDP players")
	}
}
