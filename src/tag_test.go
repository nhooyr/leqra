package main

import (
	"encoding/json"
	"math"
	"testing"
)

func tagFixture() (*Game, [maxTanks]*Player) {
	g, players := objectiveFixture("tag")
	g.Rules.TeamMode = "ffa"
	for id, tank := range g.Tanks {
		if tank != nil {
			tank.Team, players[id].Team = 0, 0
		}
	}
	g.Objectives.Owner = 0
	g.ensureTagHolder()
	return g, players
}

func TestTagRandomInitialAssignmentIsUncharged(t *testing.T) {
	owners := map[int]bool{}
	for seed := int64(1); seed <= 20; seed++ {
		g := newGame(seed)
		g.Rules.Mode = "tag"
		players := testPlayers(3)
		g.startMatch(players)
		owner, reds := g.Objectives.Owner, 0
		owners[owner] = true
		for id, tank := range g.Tanks {
			if tank == nil {
				continue
			}
			if tank.Color == tankColors[1] {
				reds++
				if id != owner {
					t.Fatal("a non-IT tank is red")
				}
			} else if tank.Color != tankColors[0] {
				t.Fatal("a non-IT tank is not blue")
			}
			if g.Scores[id] != 0 {
				t.Fatal("initial assignment counted as a tag")
			}
		}
		if reds != 1 || owner < 0 {
			t.Fatal("expected exactly one initial IT tank", owner, reds)
		}
	}
	if len(owners) < 2 {
		t.Fatal("initial IT assignment never varied with the random seed")
	}
}

func TestTagTransfersAndProtection(t *testing.T) {
	g, players := tagFixture()
	red, blue, other := g.Tanks[0], g.Tanks[1], g.Tanks[2]
	g.hurt(red, &Bullet{Owner: blue.ID})
	if blue.TagProtection != 2 || g.Objectives.Owner != red.ID {
		t.Fatal("hitting IT did not grant the shooter two seconds of protection")
	}
	g.hurt(blue, &Bullet{Owner: red.ID})
	if g.Objectives.Owner != red.ID || g.Scores[blue.ID] != 0 {
		t.Fatal("IT tagged a protected tank")
	}
	g.step(.1, [maxTanks]Input{}, players)
	if math.Abs(blue.TagProtection-1.9) > 1e-9 {
		t.Fatal("protection did not expire with simulation time", blue.TagProtection)
	}
	// Blue attacks remove protection even if an unrelated immunity is active.
	blue.Invulnerable = 1
	g.hurt(blue, &Bullet{Owner: other.ID})
	if blue.TagProtection != 0 || !blue.Alive || g.Objectives.Owner != red.ID {
		t.Fatal("blue-on-blue hit did not remove earned protection without tagging")
	}
	blue.Invulnerable = 0
	g.hurt(blue, &Bullet{Owner: red.ID})
	if g.Objectives.Owner != blue.ID || g.Scores[blue.ID] != 1 || !blue.Alive || !red.Alive || blue.Color != tankColors[1] || red.Color != tankColors[0] {
		t.Fatal("red hit did not transfer IT immediately without a death")
	}
	if blue.stats.Color != blue.Color || red.stats.Color != red.Color {
		t.Fatal("Tag match report retained colors from the previous roles")
	}
	// The same projectile's owner is now blue; it can no longer tag another blue.
	g.hurt(other, &Bullet{Owner: red.ID})
	if g.Objectives.Owner != blue.ID || g.Scores[other.ID] != 0 {
		t.Fatal("an in-flight projectile used its owner's previous role")
	}
	g.hurt(blue, &Bullet{Owner: red.ID})
	if red.TagProtection != 2 {
		t.Fatal("previous IT could not earn protection in its new role")
	}
	for i := 0; i < 20; i++ {
		g.step(.1, [maxTanks]Input{}, players)
	}
	g.hurt(red, &Bullet{Owner: blue.ID})
	if g.Objectives.Owner != red.ID || g.Scores[red.ID] != 1 {
		t.Fatal("expired protection still prevented a tag")
	}
}

func TestTagWeaponsAndDefensesNeverKill(t *testing.T) {
	for _, kind := range []string{"normal", "rapid", "scatter", "homing", "laser", "cannon", "grenade", "starman"} {
		t.Run(kind, func(t *testing.T) {
			g, _ := tagFixture()
			red, blue := g.Tanks[0], g.Tanks[1]
			b := &Bullet{Owner: red.ID, Kind: kind}
			blue.TagProtection = 2
			g.hurt(blue, b)
			if g.Objectives.Owner != red.ID || !blue.Alive {
				t.Fatal("weapon bypassed earned protection")
			}
			blue.TagProtection = 0
			g.hurt(blue, b)
			if g.Objectives.Owner != blue.ID || !blue.Alive || blue.stats.Deaths != 0 || red.stats.Eliminations != 0 {
				t.Fatal("weapon caused a death or did not tag")
			}
		})
	}
	g, _ := tagFixture()
	red, blue := g.Tanks[0], g.Tanks[1]
	blue.Shield, blue.ShieldCharges = 10, 1
	g.hurt(blue, &Bullet{Owner: red.ID})
	if blue.Shield != 0 || g.Objectives.Owner != red.ID {
		t.Fatal("ordinary Tag hit bypassed Shield")
	}
	blue.Invulnerable = 0
	red.StarmanTime = 10
	g.starmanRam(red, blue)
	if g.Objectives.Owner != blue.ID || !blue.Alive || !red.Alive {
		t.Fatal("Starman ram failed to tag without killing")
	}
}

func TestTagActualProjectileAndBlueCancellation(t *testing.T) {
	g, _ := tagFixture()
	red, blue, other := g.Tanks[0], g.Tanks[1], g.Tanks[2]
	blue.TagProtection, blue.Invulnerable = 2, 1
	b := &Bullet{Owner: other.ID, Kind: "normal", R: 3}
	target, _ := g.projectileTankHit(b, blue.X-40, blue.Y, 80, 0)
	if target != blue {
		t.Fatal("protected blue tank was skipped by another blue tank's projectile")
	}
	g.projectileTankImpact(b, target)
	if blue.TagProtection != 0 || !b.Dead {
		t.Fatal("projectile did not consume itself and cancel protection")
	}
	blue.Invulnerable = 0
	g.detonate(&Bullet{Owner: red.ID, Kind: "grenade", X: blue.X, Y: blue.Y})
	if g.Objectives.Owner != blue.ID || !blue.Alive {
		t.Fatal("grenade blast did not tag")
	}
}

func TestTagFiredWeaponsTransferWithoutDeaths(t *testing.T) {
	for _, weapon := range []string{"", "rapid", "scatter", "homing", "grenade", "laser", "cannon"} {
		t.Run(weapon, func(t *testing.T) {
			g, _ := tagFixture()
			red, blue := g.Tanks[0], g.Tanks[1]
			red.X, red.Y, red.Angle, red.Cooldown, red.SpawnProtected = 100, 100, 0, 0, false
			blue.X, blue.Y = 160, 100
			g.Tanks[2].X, g.Tanks[2].Y = 450, 450
			if weapon != "" {
				g.grantPower(red, weapon)
			}
			if !g.fire(red) {
				t.Fatal("weapon did not fire")
			}
			g.updateBullets(.1)
			if g.Objectives.Owner != blue.ID || g.Scores[blue.ID] != 1 || !red.Alive || !blue.Alive {
				t.Fatal("fired weapon failed to transfer IT without killing", g.Objectives.Owner, g.Scores)
			}
		})
	}
}

func TestTagBlastKeepsExactlyOneIt(t *testing.T) {
	g, _ := tagFixture()
	for id, tank := range g.Tanks {
		if tank != nil {
			tank.X, tank.Y = 200+float64(id)*20, 200
		}
	}
	g.Tanks[2].TagProtection = 2
	g.detonate(&Bullet{Owner: 0, Kind: "grenade", X: 220, Y: 200})
	if g.Objectives.Owner != 1 || g.Scores[1] != 1 || g.Scores[2] != 0 || g.Tanks[2].TagProtection != 0 {
		t.Fatal("blast did not transfer first, then use the shooter's new blue role")
	}
	reds := 0
	for _, tank := range g.Tanks {
		if tank == nil {
			continue
		}
		if !tank.Alive {
			t.Fatal("Tag blast killed a tank")
		}
		if tank.Color == tankColors[1] {
			reds++
		}
	}
	if reds != 1 {
		t.Fatal("blast left more than one IT tank", reds)
	}
}

func TestTagTimedLowestScoreAndDraw(t *testing.T) {
	for _, tied := range []bool{false, true} {
		g, players := tagFixture()
		g.Scores[0], g.Scores[1], g.Scores[2] = 3, 1, 2
		if tied {
			g.Scores[2] = 1
		}
		g.Clock = .025
		g.step(.1, [maxTanks]Input{}, players)
		want := 1
		if tied {
			want = -1
		}
		if g.Phase != "roundOver" || g.Winner != want || g.Scores[1] != 1 || math.Abs(g.stats.duration-.025) > 1e-9 {
			t.Fatal("Tag did not end at its exact deadline with the lowest count", g.Phase, g.Winner, g.Scores, g.stats.duration)
		}
		g.step(roundEndSeconds, [maxTanks]Input{}, players)
		if g.Phase != "matchOver" || g.Round != 1 {
			t.Fatal("Tag started another round or added a score-target requirement")
		}
	}
}

func TestTagProtectionExpiresAfter120ServerTicks(t *testing.T) {
	g, players := tagFixture()
	g.Tanks[1].TagProtection = 2
	for range 119 {
		g.step(tickDT, [maxTanks]Input{}, players)
	}
	if g.Tanks[1].TagProtection <= 0 {
		t.Fatal("protection expired before two seconds")
	}
	g.step(tickDT, [maxTanks]Input{}, players)
	if g.Tanks[1].TagProtection != 0 {
		t.Fatal("floating-point remainder extended protection beyond two seconds")
	}
}

func TestTagRulesAndWireState(t *testing.T) {
	rules := defaultRules()
	rules.Mode = "tag"
	if err := validateRules(rules); err != nil || rules.TimeLimit != 75 {
		t.Fatal("Tag defaults are invalid", err)
	}
	rules.TeamMode = "teams"
	if validateRules(rules) == nil {
		t.Fatal("Tag accepted team scoring")
	}
	g, _ := tagFixture()
	g.Tanks[1].TagProtection = 1.5
	wire := newHub(1).stateWire(&Room{Game: g})
	data, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Objectives ObjectiveState `json:"objectives"`
		Tanks      []Tank         `json:"tanks"`
	}
	if err := json.Unmarshal(data, &state); err != nil || state.Objectives.Mode != "tag" || state.Objectives.Owner != 0 || state.Tanks[1].TagProtection != 1.5 {
		t.Fatal("Tag role/protection did not survive the online wire", err)
	}
}

func TestTagDepartedHolderIsReassignedWithoutCount(t *testing.T) {
	g, players := tagFixture()
	r := &Room{Game: g, Players: players}
	r.clearCombatSeat(0)
	if g.Objectives.Owner == 0 || g.Objectives.Owner < 0 || g.Scores[g.Objectives.Owner] != 0 {
		t.Fatal("departing IT was not replaced without charging a tag")
	}
}
