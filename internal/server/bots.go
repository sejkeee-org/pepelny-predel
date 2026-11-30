package server

import "math"

// updateBots sets the same movement and action fields that human UDP input sets.
// Step then applies the ordinary collision, loot, combat, fog, and win rules.
func (m *Match) updateBots() {
	for slot := 0; slot < players; slot++ {
		if m.UserIDs[slot] >= 0 || m.P[slot].Dead {
			continue
		}
		m.updateBot(slot)
	}
}

func (m *Match) updateBot(slot int) {
	p := &m.P[slot]
	p.Buttons = 0
	p.MoveX, p.MoveZ = 0, 0
	if p.Down {
		return
	}
	if mate := &m.P[slot^1]; mate.Down && !mate.Dead && math.Hypot(p.X-mate.X, p.Z-mate.Z) < 12 {
		m.botMove(p, mate.X, mate.Z, 1.5)
		if math.Hypot(p.X-mate.X, p.Z-mate.Z) < 2 {
			p.Buttons = interact
		}
		return
	}
	bestEnemy, enemyDist := -1, math.Inf(1)
	for i := range m.P {
		q := &m.P[i]
		if q.Team == p.Team || q.Dead {
			continue
		}
		d := math.Hypot(q.X-p.X, q.Z-p.Z)
		if d < enemyDist {
			bestEnemy, enemyDist = i, d
		}
	}
	if bestEnemy < 0 {
		return
	}
	enemy := &m.P[bestEnemy]
	p.Yaw = math.Atan2(enemy.Z-p.Z, enemy.X-p.X)
	p.AimX, p.AimZ = enemy.X, enemy.Z
	// Bots collect nearby resources through the normal interaction rule.
	if p.Spells[0] < 0 || p.Spells[1] < 0 || p.Mana[schools[max(0, p.Spells[0])]] < 2 {
		bestLoot, lootDist := -1, 14.
		for i := range m.Loot {
			l := &m.Loot[i]
			if l.Taken || (l.Kind == 0 && p.Spells[0] >= 0 && p.Spells[1] >= 0) {
				continue
			}
			d := math.Hypot(l.X-p.X, l.Z-p.Z)
			if d < lootDist {
				bestLoot, lootDist = i, d
			}
		}
		if bestLoot >= 0 && (enemyDist > 12 || lootDist < 2) {
			l := &m.Loot[bestLoot]
			m.botMove(p, l.X, l.Z, 1.2)
			if lootDist < 2 && m.Ticks%botPickupInterval == 0 {
				p.Buttons = interact
			}
			return
		}
	}
	if enemyDist > 8 {
		m.botMove(p, enemy.X, enemy.Z, 7)
		p.Buttons |= 1 // Sprint through the ordinary movement rule.
	} else if enemyDist < 3 {
		m.botMove(p, p.X-(enemy.X-p.X), p.Z-(enemy.Z-p.Z), 0)
	}
	if enemyDist < 17 && !m.blocked(p.X, p.Z, enemy.X, enemy.Z) {
		p.Buttons |= impulse
	}
	if enemyDist < 31 {
		if p.Spells[0] >= 0 && p.Mana[schools[p.Spells[0]]] >= costs[p.Spells[0]] {
			p.Buttons |= spellOne
		} else if p.Spells[1] >= 0 && p.Mana[schools[p.Spells[1]]] >= costs[p.Spells[1]] {
			p.Buttons |= spellTwo
		}
	}
	if p.HP < 55 && p.Medkits > 0 {
		p.Buttons |= heal
	}
	if p.Armor < 20 && p.Plates > 0 {
		p.Buttons |= plate
	}
}

func (m *Match) botMove(p *Player, x, z, stopAt float64) {
	dx, dz := x-p.X, z-p.Z
	d := math.Hypot(dx, dz)
	if d <= stopAt || d < 0.01 {
		return
	}
	p.MoveX, p.MoveZ = dx/d, dz/d
	if m.obstacleAt(p.X+p.MoveX*.4, p.Z+p.MoveZ*.4) {
		p.MoveX, p.MoveZ = -p.MoveZ, p.MoveX
	}
}
