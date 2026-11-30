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

func TestSuccessfulCastAppearsInSnapshot(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.Spells[0] = 0
	p.Mana[0] = 1
	m.cast(0, 0, 1)
	if got := m.Snapshot(1)[32+11]; got != 0x11 {
		t.Fatalf("cast event missing from player snapshot: %x", got)
	}
	m.cast(0, 0, 1.1)
	if got := m.Snapshot(1)[32+11]; got != 0x11 {
		t.Fatalf("rejected cast changed event: %x", got)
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
	m.Ticks = 300 * tickRate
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

func TestInputReceiptMaskTracksLossAndReordering(t *testing.T) {
	m := fixture()
	packet := make([]byte, 13)
	for _, seq := range []uint16{10, 12, 11} {
		binary.LittleEndian.PutUint16(packet, seq)
		m.Input(0, packet)
	}
	if m.P[0].Seq != 12 || m.P[0].InputMask != 0b111 {
		t.Fatalf("reordered UDP input not tracked: seq=%d mask=%016b", m.P[0].Seq, m.P[0].InputMask)
	}
	if got := binary.LittleEndian.Uint16(m.Snapshot(0)[30:32]); got != 0b111 {
		t.Fatalf("input receipt mask missing from snapshot: %016b", got)
	}
	m = fixture()
	for _, seq := range []uint16{65535, 0, 1} {
		binary.LittleEndian.PutUint16(packet, seq)
		m.Input(0, packet)
	}
	if m.P[0].Seq != 1 || m.P[0].InputMask != 0b111 {
		t.Fatalf("sequence wrap was not tracked: seq=%d mask=%016b", m.P[0].Seq, m.P[0].InputMask)
	}
}

func TestMovementSpeedAt64Ticks(t *testing.T) {
	m := fixture()
	m.Ticks = 23 * tickRate
	p := &m.P[0]
	p.X, p.Z = 0, 0
	p.MoveX = 1
	for range tickRate {
		m.Step()
	}
	if math.Abs(p.X-5.5) > 0.01 {
		t.Fatalf("one second of walking moved %f meters", p.X)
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
	m.Ticks = 23 * tickRate
	m.Step()
	if len(m.Zones) != 0 {
		t.Fatal("expired zones still consume simulation time")
	}
}

func TestReplaceSpellDropsOldAndPreservesCooldown(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X, p.Z = 0, 0
	p.Spells = [2]int{0, 2}
	p.Cool[0] = 9
	p.Cool[4] = 3
	m.Loot = []Loot{{X: 0, Z: 0, Kind: 0, Value: 4}}
	p.Buttons = interact | spellOne
	m.interact(0, 1)
	if p.Spells[0] != 4 || p.Spells[1] != 2 || !m.Loot[0].Taken || len(m.Loot) != 2 || m.Loot[1].Value != 0 {
		t.Fatalf("replacement failed: %+v %+v", p.Spells, m.Loot)
	}
	if p.Cool[0] != 9 || p.Cool[4] != 3 {
		t.Fatal("replacement reset spell cooldown")
	}
	m.interact(0, 1.1)
	if p.Spells[0] != 4 {
		t.Fatal("held pickup immediately reacquired dropped spell")
	}
	m.interact(0, 1.5)
	if p.Spells[0] != 4 {
		t.Fatal("held pickup reacquired dropped spell after delay")
	}
}

func TestHeldInteractPicksNearbyLoot(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X, p.Z = 0, 0
	p.Buttons = interact
	m.Loot = []Loot{
		{X: 1, Z: 0, Kind: 1, Value: 0},
		{X: 2.5, Z: 0, Kind: 1, Value: 1},
	}
	m.interact(0, 1)
	m.interact(0, 1.25)
	if !m.Loot[0].Taken || !m.Loot[1].Taken || p.Mana[0] != 3 || p.Mana[1] != 3 {
		t.Fatalf("held interact did not collect both items: %+v %+v", m.Loot, p.Mana)
	}
}

func TestUnavailableLootDoesNotBlockPickup(t *testing.T) {
	m := fixture()
	p := &m.P[0]
	p.X, p.Z = 0, 0
	p.Medkits = 2
	p.Buttons = interact
	m.Loot = []Loot{
		{X: 0.4, Z: 0, Kind: 3},
		{X: 2.5, Z: 0, Kind: 1, Value: 2},
	}
	m.interact(0, 1)
	if m.Loot[0].Taken || !m.Loot[1].Taken || p.Mana[2] != 3 {
		t.Fatalf("unavailable item blocked nearby mana: %+v %+v", m.Loot, p.Mana)
	}
}

func TestManaTransferAndDuoPing(t *testing.T) {
	m := fixture()
	m.Ticks = 23 * tickRate
	a := &m.P[0]
	a.X, a.Z = 0, 0
	a.Mana[2] = 6
	a.Buttons = dropMana | (2 << 8) | ping
	a.AimX = 20
	a.AimZ = 0
	m.Step()
	if a.Mana[2] != 3 || m.Loot[len(m.Loot)-1].Kind != 1 || m.Loot[len(m.Loot)-1].Value != 2 {
		t.Fatal("mana transfer failed")
	}
	if m.Pings[0].X != 20 || m.Pings[1].Until != 0 {
		t.Fatal("ping leaked to other team")
	}
	firstCount := len(m.Loot)
	m.Step()
	if len(m.Loot) != firstCount {
		t.Fatal("held drop duplicated mana")
	}
	teammate := m.Snapshot(1)
	opponent := m.Snapshot(2)
	if teammate[len(teammate)-1] == 0 || opponent[len(opponent)-1] != 0 {
		t.Fatal("ping not restricted to duo")
	}
}

func TestPillarBlocksMovementAndProjectile(t *testing.T) {
	m := fixture()
	m.Ticks = 23 * tickRate
	a, b := &m.P[0], &m.P[2]
	a.X, a.Z, a.Yaw = 0, 0, 0
	b.X, b.Z = 34, 0
	m.attack(0, 40, 24, false)
	if b.HP != 100 {
		t.Fatal("pillar did not block projectile")
	}
	a.X, a.Z = 29.8, 0
	a.MoveX = 1
	for i := 0; i < 15; i++ {
		m.Step()
	}
	if a.X >= 30 {
		t.Fatalf("player crossed pillar: %f", a.X)
	}
}

func TestLandingLeaderChoiceAndProtection(t *testing.T) {
	m := fixture()
	leader := make([]byte, 13)
	binary.LittleEndian.PutUint16(leader, 1)
	binary.LittleEndian.PutUint16(leader[6:], landSelect|2<<14)
	m.Input(0, leader)
	mate := make([]byte, 13)
	binary.LittleEndian.PutUint16(mate, 1)
	binary.LittleEndian.PutUint16(mate[6:], landSelect|1<<14)
	m.Input(1, mate)
	m.Ticks = 20*tickRate - 1
	m.Step()
	if m.P[0].X < 145 || m.P[1].X < 145 {
		t.Fatalf("leader landing choice ignored: %+v %+v", m.P[0].X, m.P[1].X)
	}
	start := m.P[0].X
	m.P[0].MoveX = 1
	m.Step()
	if m.P[0].X != start {
		t.Fatal("player moved during landing protection")
	}
	m.Ticks = 23*tickRate - 1
	m.Step()
	if m.P[0].X <= start {
		t.Fatal("player did not move when landing opened")
	}
	if len(m.Loot) < 200 {
		t.Fatal("starter loot not placed at landing pads")
	}
}

func TestSimultaneousFinalEliminationIsDraw(t *testing.T) {
	m := fixture()
	for i := 2; i < 16; i++ {
		m.eliminate(i)
	}
	m.hurt(0, 110, false)
	m.hurt(1, 110, false)
	m.resolve()
	if !m.Done() || !m.Draw || m.Winner != -1 {
		t.Fatalf("expected draw, winner=%d draw=%v", m.Winner, m.Draw)
	}
}
