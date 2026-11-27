package server

import (
	"encoding/binary"
	"math"
	"testing"
)

func fixture() *Match {
	ids := make([]int64, 16)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	return NewMatch("test", ids)
}
func TestEightDuosAndCompactSnapshot(t *testing.T) {
	m := fixture()
	for i := range m.P {
		if m.P[i].Team != i/2 {
			t.Fatalf("slot %d assigned team %d", i, m.P[i].Team)
		}
	}
	packet := m.Snapshot(0)
	if len(packet) > 512 {
		t.Fatalf("UDP snapshot exceeds compact budget: %d", len(packet))
	}
	if packet[0] != 2 || packet[7] != 0 || packet[20] > 32 {
		t.Fatalf("invalid snapshot header: %v", packet[:24])
	}
}
func TestManaCooldownAndFriendlyFire(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X = 0
	p.Z = 0
	p.Yaw = 0
	p.Spells[0] = 0
	p.Mana[0] = 2
	mate := &m.P[1]
	mate.X = 4
	mate.Z = 0
	enemy := &m.P[2]
	enemy.X = 8
	enemy.Z = 0
	before := enemy.HP
	m.cast(0, 0, 1)
	if enemy.HP >= before || mate.HP != 100 || p.Mana[0] != 1 {
		t.Fatalf("cast result enemy=%f mate=%f mana=%d", enemy.HP, mate.HP, p.Mana[0])
	}
	m.cast(0, 0, 1.5)
	if p.Mana[0] != 1 {
		t.Fatal("cooldown bypassed")
	}
	m.cast(0, 0, 2.2)
	if p.Mana[0] != 0 {
		t.Fatal("second cast after cooldown failed")
	}
}
func TestInvalidPlacementKeepsMana(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X = 0
	p.Z = 0
	p.Spells[0] = 3
	p.Mana[1] = 3
	p.AimX = 100
	m.cast(0, 0, 1)
	if p.Mana[1] != 3 || len(m.Walls) != 0 {
		t.Fatal("invalid wall placement consumed mana")
	}
}
func TestDownReviveAndFinalDuo(t *testing.T) {
	m := fixture()
	a, b := &m.P[0], &m.P[1]
	a.X, b.X = 0, 1
	a.Z, b.Z = 0, 0
	m.hurt(1, 110, false)
	if !b.Down || b.Dead {
		t.Fatal("player should be down")
	}
	m.interact(0, 1)
	m.interact(0, 5.1)
	if b.Down || b.HP != 30 {
		t.Fatalf("revive failed: %+v", *b)
	}
	for i := 2; i < 16; i++ {
		m.eliminate(i)
	}
	m.resolve()
	if !m.Done() || m.Winner != 0 || m.Draw {
		t.Fatalf("unexpected winner: %d draw=%v", m.Winner, m.Draw)
	}
}
func TestFogEscalatesAndBypassesArmor(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X = 238
	p.Z = 238
	p.Armor = 60
	m.Ticks = 300 * 30
	m.Step()
	if p.Armor != 60 || p.HP >= 100 {
		t.Fatalf("fog should bypass armor: hp=%f armor=%f", p.HP, p.Armor)
	}
	if math.Abs(m.radius(660)) >= 31 {
		t.Fatal("final radius did not contract")
	}
}
func TestInputSequence(t *testing.T) {
	m := fixture()
	packet := make([]byte, 13)
	binary.LittleEndian.PutUint16(packet, 10)
	packet[2] = 127
	m.Input(0, packet)
	packet[2] = 0
	binary.LittleEndian.PutUint16(packet, 9)
	m.Input(0, packet)
	if m.P[0].MoveX != 1 {
		t.Fatal("stale UDP input applied")
	}
}

func TestGeneratedManaAndStepRange(t *testing.T) {
	m := fixture()
	for _, loot := range m.Loot {
		if loot.Kind == 1 && (loot.Value < 0 || loot.Value > 3) {
			t.Fatalf("invalid mana school: %d", loot.Value)
		}
	}
	p := &m.P[0]
	p.X, p.Z = 0, 0
	p.Spells[0] = 7
	p.Mana[3] = 2
	p.AimX = 80
	m.cast(0, 0, 1)
	if p.X != 0 || p.Mana[3] != 2 {
		t.Fatal("step bypassed range check")
	}
	p.AimX = 6
	m.cast(0, 0, 1)
	if p.X != 6 || p.Mana[3] != 0 {
		t.Fatal("valid step rejected")
	}
}

func TestIceWallAbsorbsProjectilesAndMarkStaysWithDuo(t *testing.T) {
	m := fixture()
	a, b := &m.P[0], &m.P[2]
	a.X, a.Z, a.Yaw = 0, 0, 0
	b.X, b.Z = 10, 0
	m.Walls = []Wall{{X: 5, Z: 0, HP: 120, Until: 7}}
	m.attack(0, 35, 24, false)
	if b.HP != 100 || m.Walls[0].HP != 96 {
		t.Fatalf("wall failed: hp=%f wall=%f", b.HP, m.Walls[0].HP)
	}
	m.Walls = nil
	a.Spells[0] = 6
	a.Mana[3] = 1
	m.cast(0, 0, 1)
	if b.MarkedTeam != 0 || b.MarkedUntil != 4 {
		t.Fatal("shadow mark missing")
	}
	allyView := m.Snapshot(1)
	enemyView := m.Snapshot(3)
	if allyView[32+2*12+10] != 1 || enemyView[32+2*12+10] != 0 {
		t.Fatal("mark leaked to enemy team or hidden from ally")
	}
}

func TestHeatZonesExpire(t *testing.T) {
	m := fixture()
	m.Zones = []Zone{{X: 0, Z: 0, Start: 0, Until: 1}}
	m.Ticks = 30
	m.Step()
	if len(m.Zones) != 0 {
		t.Fatal("expired zones still consume simulation time")
	}
}
