package server

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
	"time"
)

const players = 16
const (
	impulse  = 1 << 1
	spellOne = 1 << 2
	spellTwo = 1 << 3
	interact = 1 << 4
	heal     = 1 << 5
	plate    = 1 << 6
)

var schools = [8]int{0, 0, 1, 1, 2, 2, 3, 3}
var costs = [8]uint8{1, 3, 1, 3, 2, 2, 1, 2}
var cooldown = [8]float64{1.1, 12, 1.8, 14, 3.5, 9, 4, 10}

type Player struct {
	X, Z, VX, VZ, Yaw                                                            float64
	HP, Armor                                                                    float64
	Mana                                                                         [4]uint8
	Spells                                                                       [2]int
	Cool                                                                         [8]float64
	ImpulseCool, DownUntil, Revive, HealUntil, PlateUntil, SlowUntil, SpeedUntil float64
	Medkits, Plates                                                              uint8
	Class, Team                                                                  int
	Down, Dead                                                                   bool
	Input                                                                        uint16
	Buttons                                                                      uint16
	Seq                                                                          uint16
	MoveX, MoveZ                                                                 float64
	AimX, AimZ                                                                   float64
	MarkedUntil                                                                  float64
	MarkedTeam                                                                   int
	BurnUntil, BurnDPS                                                           float64
	PyroNext                                                                     [players]float64
}
type Loot struct {
	X, Z        float64
	Kind, Value int
	Taken       bool
}
type Wall struct{ X, Z, HP, Until float64 }
type Zone struct {
	X, Z, Start, Until float64
	Team               int
}
type Match struct {
	ID             string
	Started, Ended time.Time
	Ticks          uint32
	P              [players]Player
	Loot           []Loot
	Walls          []Wall
	Zones          []Zone
	Winner         int
	Draw           bool
}

func NewMatch(id string, ids []int64) *Match {
	m := &Match{ID: id, Started: time.Now(), Winner: -1}
	for i := range m.P {
		a := float64(i/2) * math.Pi / 4
		offset := float64(i%2)*4 - 2
		p := &m.P[i]
		p.X = 180*math.Cos(a) - offset*math.Sin(a)
		p.Z = 180*math.Sin(a) + offset*math.Cos(a)
		p.HP = 100
		p.Team = i / 2
		p.Spells = [2]int{-1, -1}
		for j := 0; j < 4; j++ {
			m.Loot = append(m.Loot, Loot{X: p.X + float64(j%2)*3 - 2, Z: p.Z + float64(j/2)*3 - 2, Kind: 0, Value: j % 8}, Loot{X: p.X + float64(j%2)*4 + 2, Z: p.Z + float64(j/2)*4 + 2, Kind: 1, Value: j % 4})
		}
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	r := rand.New(rand.NewSource(int64(h.Sum64())))
	for i := 0; i < 160; i++ {
		kind := i % 5
		value := i % 8
		if kind == 1 {
			value = i % 4
		}
		m.Loot = append(m.Loot, Loot{X: r.Float64()*440 - 220, Z: r.Float64()*440 - 220, Kind: kind, Value: value})
	}
	return m
}
func (m *Match) Input(slot int, b []byte) {
	if slot < 0 || slot >= players || len(b) < 13 {
		return
	}
	p := &m.P[slot]
	seq := binary.LittleEndian.Uint16(b)
	if p.Input != 0 && int16(seq-p.Input) <= 0 {
		return
	}
	p.Input = seq
	p.MoveX = float64(int8(b[2])) / 127
	p.MoveZ = float64(int8(b[3])) / 127
	p.Yaw = float64(binary.LittleEndian.Uint16(b[4:])) * 2 * math.Pi / 65535
	p.Buttons = binary.LittleEndian.Uint16(b[6:])
	p.AimX = float64(int16(binary.LittleEndian.Uint16(b[8:]))) / 10
	p.AimZ = float64(int16(binary.LittleEndian.Uint16(b[10:]))) / 10
	p.Seq = seq
}
func (m *Match) Step() {
	if !m.Ended.IsZero() {
		return
	}
	m.Ticks++
	now := float64(m.Ticks) / 30
	for i := range m.P {
		p := &m.P[i]
		if p.Dead {
			continue
		}
		if p.Down && now >= p.DownUntil {
			m.eliminate(i)
			continue
		}
		speed := 5.5
		if p.Buttons&1 != 0 && !p.Down {
			speed = 8
			p.HealUntil = 0
			p.PlateUntil = 0
		}
		if now < p.SlowUntil {
			speed *= .75
		}
		if now < p.SpeedUntil {
			speed *= 1.15
		}
		if p.Down {
			speed = 1.2
		}
		mx, mz := p.MoveX, p.MoveZ
		length := math.Hypot(mx, mz)
		if length > 1 {
			mx /= length
			mz /= length
		}
		p.X = clamp(p.X+mx*speed/30, -238, 238)
		p.Z = clamp(p.Z+mz*speed/30, -238, 238)
		if p.Down {
			continue
		}
		if p.Buttons&impulse != 0 && now >= p.ImpulseCool {
			m.attack(i, 18, 10, false)
			p.ImpulseCool = now + 1.2
			p.HealUntil = 0
			p.PlateUntil = 0
		}
		if p.Buttons&spellOne != 0 {
			m.cast(i, 0, now)
		}
		if p.Buttons&spellTwo != 0 {
			m.cast(i, 1, now)
		}
		if p.Buttons&interact != 0 {
			m.interact(i, now)
		} else {
			p.Revive = 0
		}
		if p.Buttons&heal != 0 && p.Medkits > 0 && p.HP < 100 && p.HealUntil == 0 {
			p.HealUntil = now + 3.5
			if p.Class == 5 {
				p.HealUntil = now + 2.5
			}
		}
		if p.HealUntil > 0 && now >= p.HealUntil {
			p.HP = math.Min(100, p.HP+45)
			p.Medkits--
			p.HealUntil = 0
		}
		if p.Buttons&plate != 0 && p.Plates > 0 && p.Armor < 60 && p.PlateUntil == 0 {
			p.PlateUntil = now + 2.5
		}
		if p.PlateUntil > 0 && now >= p.PlateUntil {
			p.Armor = math.Min(60, p.Armor+30)
			p.Plates--
			p.PlateUntil = 0
		}
		radius := m.radius(now)
		if math.Hypot(p.X, p.Z) > radius && now >= 120 {
			damage := 4.
			if now >= 300 {
				damage = 7
			}
			if now >= 480 {
				damage = 11
			}
			if now >= 660 {
				damage = 12 + 4*math.Floor((now-660)/20)
			}
			m.hurt(i, damage/30, true)
		}
		for _, z := range m.Zones {
			if now >= z.Start && now < z.Until && z.Team != p.Team && math.Hypot(p.X-z.X, p.Z-z.Z) <= 3 {
				m.hurt(i, 10./30, false)
			}
		}
		if now < p.BurnUntil {
			m.hurt(i, p.BurnDPS/30, false)
		}
	}
	m.resolve()
	for i := 0; i < len(m.Walls); i++ {
		if m.Walls[i].Until <= now || m.Walls[i].HP <= 0 {
			m.Walls = append(m.Walls[:i], m.Walls[i+1:]...)
			i--
		}
	}
	for i := 0; i < len(m.Zones); i++ {
		if m.Zones[i].Until <= now {
			m.Zones = append(m.Zones[:i], m.Zones[i+1:]...)
			i--
		}
	}
}
func (m *Match) radius(t float64) float64 {
	switch {
	case t < 120:
		return 240
	case t < 300:
		return 240 - (t-120)*100/180
	case t < 480:
		return 140 - (t-300)/3
	case t < 660:
		return 80 - (t-480)*50/180
	default:
		return math.Max(0, 30-(t-660)*.2)
	}
}
func (m *Match) hurt(i int, d float64, fog bool) {
	p := &m.P[i]
	if p.Dead {
		return
	}
	p.HealUntil = 0
	p.PlateUntil = 0
	p.Revive = 0
	if p.Down {
		p.HP -= d
		if p.HP <= 0 {
			m.eliminate(i)
		}
		return
	}
	if !fog {
		absorbed := math.Min(p.Armor, d)
		p.Armor -= absorbed
		d -= absorbed
	}
	p.HP -= d
	if p.HP <= 0 {
		p.Down = true
		p.HP = 40
		p.DownUntil = float64(m.Ticks)/30 + 20
	}
}
func (m *Match) eliminate(i int) {
	p := &m.P[i]
	p.Dead = true
	p.Down = false
	p.HP = 0
	for _, sp := range p.Spells {
		if sp >= 0 {
			m.Loot = append(m.Loot, Loot{X: p.X, Z: p.Z, Kind: 0, Value: sp})
		}
	}
	for school, amount := range p.Mana {
		if amount > 0 {
			m.Loot = append(m.Loot, Loot{X: p.X + 1, Z: p.Z, Kind: 1, Value: school})
		}
	}
}
func (m *Match) resolve() {
	alive := map[int]bool{}
	for i := range m.P {
		p := &m.P[i]
		if !p.Dead && !p.Down {
			alive[p.Team] = true
		}
	}
	for i := range m.P {
		p := &m.P[i]
		if !alive[p.Team] && !p.Dead {
			m.eliminate(i)
		}
	}
	if len(alive) <= 1 {
		m.Ended = time.Now()
		for team := range alive {
			m.Winner = team
		}
		m.Draw = len(alive) == 0
	}
}
func (m *Match) attack(i int, rangeM, damage float64, slow bool) int {
	p := &m.P[i]
	best := -1
	bestD := rangeM
	dx, dz := math.Cos(p.Yaw), math.Sin(p.Yaw)
	for j := range m.P {
		q := &m.P[j]
		if q.Team == p.Team || q.Dead {
			continue
		}
		vx, vz := q.X-p.X, q.Z-p.Z
		along := vx*dx + vz*dz
		perp := math.Abs(vx*dz - vz*dx)
		if along >= 0 && along < bestD && perp < 1.5 {
			best = j
			bestD = along
		}
	}
	endX, endZ := p.X+dx*rangeM, p.Z+dz*rangeM
	if best >= 0 {
		endX, endZ = m.P[best].X, m.P[best].Z
	}
	if wall := m.wallAtLine(p.X, p.Z, endX, endZ); wall != nil {
		wall.HP -= damage
		return -1
	}
	if best >= 0 {
		m.hurt(best, damage, false)
		if slow {
			m.P[best].SlowUntil = float64(m.Ticks)/30 + 1.5
		}
	}
	return best
}
func (m *Match) wallAtLine(x, z, tx, tz float64) *Wall {
	var hit *Wall
	closest := math.Inf(1)
	for i := range m.Walls {
		w := &m.Walls[i]
		dx, dz := tx-x, tz-z
		length2 := dx*dx + dz*dz
		if length2 == 0 {
			continue
		}
		u := clamp(((w.X-x)*dx+(w.Z-z)*dz)/length2, 0, 1)
		if math.Hypot(x+u*dx-w.X, z+u*dz-w.Z) < 2 && u < closest && w.HP > 0 {
			hit = w
			closest = u
		}
	}
	return hit
}
func (m *Match) blocked(x, z, tx, tz float64) bool { return m.wallAtLine(x, z, tx, tz) != nil }
func (m *Match) cast(i, slot int, now float64) {
	p := &m.P[i]
	sp := p.Spells[slot]
	if sp < 0 || now < p.Cool[sp] || p.Mana[schools[sp]] < costs[sp] {
		return
	}
	if (sp == 3 && math.Hypot(p.AimX-p.X, p.AimZ-p.Z) > 15) || (sp == 1 && math.Hypot(p.AimX-p.X, p.AimZ-p.Z) > 20) {
		return
	}
	if sp == 7 && (math.Hypot(p.AimX-p.X, p.AimZ-p.Z) > 7 || math.Abs(p.AimX) > 238 || math.Abs(p.AimZ) > 238 || m.blocked(p.X, p.Z, p.AimX, p.AimZ)) {
		return
	}
	p.Mana[schools[sp]] -= costs[sp]
	p.Cool[sp] = now + cooldown[sp]
	p.HealUntil = 0
	p.PlateUntil = 0
	switch sp {
	case 0:
		hit := m.attack(i, 35, 24, false)
		if p.Class == 0 && hit >= 0 && now >= p.PyroNext[hit] {
			m.P[hit].BurnUntil = now + 2
			m.P[hit].BurnDPS = 3
			p.PyroNext[hit] = now + 6
		}
	case 1:
		m.Zones = append(m.Zones, Zone{X: p.AimX, Z: p.AimZ, Start: now + .5, Until: now + 4.5, Team: p.Team})
	case 2:
		m.attack(i, 40, 20, true)
	case 3:
		duration := 7.
		if p.Class == 1 {
			duration = 9
		}
		m.Walls = append(m.Walls, Wall{X: p.AimX, Z: p.AimZ, HP: 120, Until: now + duration})
	case 4:
		m.attack(i, 32, 34, false)
	case 5:
		for j := range m.P {
			q := &m.P[j]
			dx, dz := q.X-p.X, q.Z-p.Z
			if q.Team != p.Team && !q.Dead && math.Hypot(dx, dz) < 8 && dx*math.Cos(p.Yaw)+dz*math.Sin(p.Yaw) > math.Hypot(dx, dz)*.5 && !m.blocked(p.X, p.Z, q.X, q.Z) {
				m.hurt(j, 8, false)
				q.X += 3 * math.Cos(p.Yaw)
				q.Z += 3 * math.Sin(p.Yaw)
				q.Revive = 0
			}
		}
	case 6:
		if hit := m.attack(i, 30, 12, false); hit >= 0 {
			m.P[hit].MarkedTeam = p.Team
			m.P[hit].MarkedUntil = now + 3
		}
	case 7:
		p.X = p.AimX
		p.Z = p.AimZ
	}
	if p.Class == 2 && (sp == 4 || sp == 5) {
		p.SpeedUntil = now + 2
	}
}
func (m *Match) interact(i int, now float64) {
	p := &m.P[i]
	mate := &m.P[i^1]
	if mate.Down && math.Hypot(p.X-mate.X, p.Z-mate.Z) < 2 {
		if p.Revive == 0 {
			p.Revive = now
		}
		required := 4.
		if p.Class == 3 {
			required = 3
		}
		if now-p.Revive >= required {
			mate.Down = false
			mate.HP = 30
			mate.DownUntil = 0
			p.Revive = 0
		}
		return
	}
	p.Revive = 0
	best := -1
	dist := 2.
	for j := range m.Loot {
		l := &m.Loot[j]
		if l.Taken {
			continue
		}
		d := math.Hypot(l.X-p.X, l.Z-p.Z)
		if d < dist {
			best = j
			dist = d
		}
	}
	if best < 0 {
		return
	}
	l := &m.Loot[best]
	switch l.Kind {
	case 0:
		if p.Spells[0] == l.Value || p.Spells[1] == l.Value {
			return
		}
		if p.Spells[0] < 0 {
			p.Spells[0] = l.Value
		} else if p.Spells[1] < 0 {
			p.Spells[1] = l.Value
		} else {
			return
		}
	case 1:
		p.Mana[l.Value] = uint8(math.Min(12, float64(p.Mana[l.Value])+3))
	case 2:
		p.Armor = 60
	case 3:
		if p.Medkits >= 2 {
			return
		}
		p.Medkits++
	case 4:
		if p.Plates >= 3 {
			return
		}
		p.Plates++
	}
	l.Taken = true
}
func (m *Match) Snapshot(slot int) []byte {
	p := &m.P[slot]
	b := make([]byte, 32+players*12)
	b[0] = 2
	binary.LittleEndian.PutUint32(b[1:], m.Ticks)
	binary.LittleEndian.PutUint16(b[5:], p.Seq)
	b[7] = byte(slot)
	b[8] = byte(m.Winner + 1)
	if m.Draw {
		b[9] = 1
	}
	binary.LittleEndian.PutUint16(b[10:], uint16(math.Round(m.radius(float64(m.Ticks)/30)*10)))
	b[12] = byte(p.Spells[0] + 1)
	b[13] = byte(p.Spells[1] + 1)
	b[14] = p.Medkits
	b[15] = p.Plates
	copy(b[16:20], p.Mana[:])
	now := float64(m.Ticks) / 30
	for slot, sp := range p.Spells {
		if sp >= 0 {
			binary.LittleEndian.PutUint16(b[24+slot*2:], uint16(math.Round(math.Max(0, p.Cool[sp]-now)*10)))
		}
	}
	binary.LittleEndian.PutUint16(b[28:], uint16(math.Round(math.Max(0, p.ImpulseCool-now)*10)))
	for i, q := range m.P {
		o := 32 + i*12
		binary.LittleEndian.PutUint16(b[o:], uint16(int16(math.Round(q.X*10))))
		binary.LittleEndian.PutUint16(b[o+2:], uint16(int16(math.Round(q.Z*10))))
		binary.LittleEndian.PutUint16(b[o+4:], uint16(math.Round(math.Mod(q.Yaw+2*math.Pi, 2*math.Pi)*65535/(2*math.Pi))))
		b[o+6] = byte(clamp(q.HP, 0, 100))
		b[o+7] = byte(clamp(q.Armor, 0, 60))
		if q.Down {
			b[o+8] = 1
		}
		if q.Dead {
			b[o+8] = 2
		}
		b[o+9] = byte(q.Team)
		if i != slot && q.MarkedTeam == p.Team && float64(m.Ticks)/30 < q.MarkedUntil {
			b[o+10] = 1
		}
	}
	var nearby []int
	for i := range m.Loot {
		if !m.Loot[i].Taken {
			nearby = append(nearby, i)
		}
	}
	sort.Slice(nearby, func(i, j int) bool {
		a, c := m.Loot[nearby[i]], m.Loot[nearby[j]]
		return math.Hypot(a.X-p.X, a.Z-p.Z) < math.Hypot(c.X-p.X, c.Z-p.Z)
	})
	if len(nearby) > 16 {
		nearby = nearby[:16]
	}
	b[20] = byte(len(nearby))
	for _, i := range nearby {
		l := m.Loot[i]
		var item [6]byte
		binary.LittleEndian.PutUint16(item[0:], uint16(int16(math.Round(l.X*10))))
		binary.LittleEndian.PutUint16(item[2:], uint16(int16(math.Round(l.Z*10))))
		item[4] = byte(l.Kind)
		item[5] = byte(l.Value)
		b = append(b, item[:]...)
	}
	for _, wall := range m.Walls {
		if b[21] >= 8 {
			break
		}
		var item [5]byte
		binary.LittleEndian.PutUint16(item[0:], uint16(int16(math.Round(wall.X*10))))
		binary.LittleEndian.PutUint16(item[2:], uint16(int16(math.Round(wall.Z*10))))
		item[4] = byte(clamp(wall.HP, 0, 120))
		b = append(b, item[:]...)
		b[21]++
	}
	for _, zone := range m.Zones {
		if b[22] >= 8 {
			break
		}
		var item [5]byte
		binary.LittleEndian.PutUint16(item[0:], uint16(int16(math.Round(zone.X*10))))
		binary.LittleEndian.PutUint16(item[2:], uint16(int16(math.Round(zone.Z*10))))
		item[4] = byte(zone.Team)
		b = append(b, item[:]...)
		b[22]++
	}
	return b
}
func (m *Match) Done() bool { return !m.Ended.IsZero() }
