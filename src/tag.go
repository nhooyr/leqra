package main

// Tag uses the ordinary score slots for counts, and the objective owner for
// the single IT tank. Role colors never alter a pilot's saved paint choice.
func (g *Game) tagMode() bool { return !g.settings().Infinity && g.settings().Mode == "tag" }

func (g *Game) ensureTagHolder() {
	if g.Objectives == nil || g.Objectives.Mode != "tag" {
		return
	}
	owner := g.Objectives.Owner
	if owner < 0 || owner >= maxTanks || g.Tanks[owner] == nil || !g.Tanks[owner].Alive {
		var eligible []int
		for id, tank := range g.Tanks {
			if tank != nil && tank.Alive {
				eligible = append(eligible, id)
			}
		}
		owner = -1
		if len(eligible) > 0 {
			owner = eligible[g.rng.Intn(len(eligible))]
		}
		g.Objectives.Owner = owner
	}
	for id, tank := range g.Tanks {
		if tank != nil {
			tank.Color = tankColors[0]
			if id == owner {
				tank.Color = tankColors[1]
			}
			if tank.stats != nil {
				tank.stats.Color = tank.Color
			}
		}
	}
}

func (g *Game) tagHit(target *Tank, bullet *Bullet) {
	if !g.canDamage(bullet.Owner, target) || !target.Alive || g.Objectives == nil {
		return
	}
	owner := g.Tanks[bullet.Owner]
	it := g.Objectives.Owner
	// Other blue tanks can remove earned protection even while it is active.
	if owner.ID != it && target.ID != it {
		target.TagProtection = 0
		return
	}
	if target.Invulnerable > 0 || target.StarmanTime > 0 || owner.ID == it && target.TagProtection > 0 {
		return
	}
	contact := g.bulletContact(target, bullet)
	if target.Shield > 0 && bullet.Kind != "starman" {
		target.ShieldCharges = shieldCount(target) - 1
		if target.ShieldCharges == 0 {
			target.Shield = 0
			refillAmmo(target)
		}
		target.Invulnerable = .35
		target.SpawnProtected = false
		g.emitContact("shield", target, owner.ID, "", contact)
		return
	}
	if target.ID == it {
		owner.TagProtection = 2
		return
	}
	g.Objectives.Owner = target.ID
	g.Scores[target.ID]++
	if target.stats != nil {
		target.stats.Score = g.Scores[target.ID]
	}
	g.ensureTagHolder()
	g.emitContact("tag", target, owner.ID, target.Name+" is IT!", contact)
}

func (g *Game) endTag() {
	if g.Phase != "playing" {
		return
	}
	winner, minimum, tied := -1, 0, false
	for id, tank := range g.Tanks {
		if tank == nil || !tank.Alive {
			continue
		}
		if winner < 0 || g.Scores[id] < minimum {
			winner, minimum, tied = id, g.Scores[id], false
		} else if g.Scores[id] == minimum {
			tied = true
		}
	}
	if tied {
		winner = -1
	}
	g.Winner = winner
	g.Phase = "roundOver"
	g.PhaseTime = roundEndSeconds
	g.roundClinched = true
	g.finishMatchStats(winner)
	g.emit("roundEnd", nil, winner, "")
}
