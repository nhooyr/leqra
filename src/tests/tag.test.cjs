"use strict"
const { test } = require("node:test"),
  assert = require("node:assert/strict"),
  vm = require("node:vm"),
  { readFileSync } = require("node:fs")
const { boot: combat, tank, bullet, declaration } = require("./godlike426-harness.cjs")
const { assetPath } = require("./web_assets.cjs")
const source = readFileSync(assetPath("game.js"), "utf8")
function boot() {
  const s = combat(),
    noop = () => {}
  Object.assign(s, {
    rules: { mode: "tag", infinity: false, teamMode: "ffa", scoreTarget: 5, timeLimit: 75 },
    currentRules: () => s.rules,
    scores: Array(8).fill(0),
    phase: "playing",
    round: 1,
    roundClock: 75,
    ROUND_END_SECONDS: 2,
    time: 0,
    updateHUD: noop,
    addLog: noop,
    addRing: noop,
    burst: noop,
    shieldSound: noop,
    shotSound: noop,
    tone: noop,
    clearInput: noop,
    finishLocalMatchStats: noop,
    winnerName: (id) => "Tank " + id,
    localMatchResult: null,
    localMatchStats: null,
    initLocalSurvival: noop,
    survivalMode: () => false,
    suddenDeath: () => false,
    survivalBreak: () => false,
    recordLocalDeath: () => assert.fail("Tag must not record a combat death"),
    impactEffect: noop,
    blastEffect: noop,
    reduceMotion: true,
    POWER: { shield: { color: "blue" }, laser: { color: "pink" } },
    LASER_COOLDOWN: 0.85,
    fire: function () {},
  })
  for (const name of [
    "tagMode",
    "tagColor",
    "syncTagColors",
    "tagHit",
    "objectiveMode",
    "objectiveState",
    "initObjectives",
    "objectiveLeader",
    "stepLocalObjectives",
    "finishRound",
    "hurt",
    "projectileTankImpact",
    "detonate",
    "fireLaser",
    "applyOnlineTankEffects",
  ])
    vm.runInContext(declaration(name), s)
  s.tanks = [0, 1, 2].map((id) =>
    tank(id, 150 + id * 130, 250, {
      team: 0,
      name: "Tank " + id,
      starmanTime: 0,
      tagProtection: 0,
      color: "saved",
    }),
  )
  s.localObjectives = { mode: "tag", owner: 0, flags: [] }
  s.syncTagColors()
  return s
}
test("Tag starts with one randomly selected uncharged IT and leaves preferences alone", () => {
  const s = boot()
  s.Math = Object.create(Math)
  s.Math.random = () => 0.5
  s.initObjectives()
  assert.equal(s.localObjectives.owner, 1)
  assert.deepEqual(Array.from(s.scores), Array(8).fill(0))
  assert.equal(s.tanks[1].color, s.COLORS[1])
  assert.equal(s.tanks[0].color, s.COLORS[0])
  assert.equal(s.rules.teamMode, "ffa")
})
test("Tag transfers at impact and each newly tagged tank gains one", () => {
  const s = boot(),
    [red, blue, other] = s.tanks
  assert.equal(s.hurt(blue, { owner: red.id, kind: "regular" }), false)
  assert.equal(s.localObjectives.owner, blue.id)
  assert.equal(s.scores[blue.id], 1)
  assert.ok(s.tanks.every((t) => t.alive))
  assert.equal(red.color, s.COLORS[0])
  assert.equal(blue.color, s.COLORS[1])
  s.hurt(other, { owner: red.id, kind: "regular" })
  assert.equal(s.localObjectives.owner, blue.id, "the old red owner's in-flight shot now acts as blue")
  assert.equal(s.scores[other.id], 0)
  s.hurt(other, { owner: blue.id, kind: "regular" })
  assert.equal(s.localObjectives.owner, other.id)
  assert.equal(s.scores[other.id], 1)
})
test("blue hits red for two seconds of protection; blue cancels protected blue even through other defenses", () => {
  const s = boot(),
    [red, blue, other] = s.tanks
  s.hurt(red, { owner: blue.id, kind: "regular" })
  assert.equal(blue.tagProtection, 2)
  s.hurt(blue, { owner: red.id, kind: "regular" })
  assert.equal(s.localObjectives.owner, red.id)
  Object.assign(blue, { shield: 8, shieldCharges: 3, invulnerable: 5, starmanTime: 5 })
  s.hurt(blue, { owner: other.id, kind: "laser" })
  assert.equal(blue.tagProtection, 0)
  assert.equal(blue.shieldCharges, 3)
  assert.equal(blue.invulnerable, 5)
  assert.equal(s.localObjectives.owner, red.id)
})
test("Tag preserves spawn, Starman and shield defenses while ignoring self and absent shooters", () => {
  for (const kind of ["regular", "starman"])
    for (const defense of ["invulnerable", "starmanTime"]) {
      const s = boot(),
        [red, blue] = s.tanks
      blue[defense] = 1
      s.hurt(blue, { owner: red.id, kind })
      assert.equal(s.localObjectives.owner, red.id)
    }
  const s = boot(),
    [red, blue] = s.tanks
  Object.assign(blue, { shield: 8, shieldCharges: 2 })
  s.hurt(blue, { owner: red.id, kind: "regular" })
  assert.equal(blue.shieldCharges, 1)
  assert.equal(s.localObjectives.owner, red.id)
  blue.invulnerable = 0
  s.hurt(blue, { owner: blue.id, kind: "regular" })
  s.hurt(blue, { owner: 7, kind: "regular" })
  assert.equal(blue.shieldCharges, 1)
  s.hurt(blue, { owner: red.id, kind: "starman" })
  assert.equal(s.localObjectives.owner, blue.id)
  assert.equal(blue.shieldCharges, 1, "Starman retains its normal shield bypass")
})
test("every projectile path and Starman tags without destroying tanks", () => {
  for (const kind of ["regular", "rapid", "scatter", "homing", "cannon", "grenade", "laser", "starman"]) {
    const s = boot(),
      [red, blue] = s.tanks
    const shot = bullet(red.id, blue.x, blue.y, kind, { id: 1, color: red.color })
    if (kind === "laser") {
      Object.assign(red, { power: "laser", charges: 3 })
      s.laserTrace = () => ({ x: red.x, y: red.y, endX: blue.x, endY: blue.y, points: [], targets: [blue] })
      s.laserEffect = () => {}
      assert.equal(s.fireLaser(red), true)
    } else if (kind === "starman") s.hurt(blue, shot)
    else s.projectileTankImpact(shot, blue)
    assert.ok(
      s.tanks.every((t) => t.alive),
      kind,
    )
    assert.equal(s.scores[blue.id], 1, kind)
    assert.equal(s.localObjectives.owner, blue.id, kind)
  }
})
test("Tag collision detection includes protected tanks so blue cancellation is not skipped", () => {
  const s = boot(),
    [, blue, other] = s.tanks
  Object.assign(blue, { invulnerable: 2, tagProtection: 2 })
  const hit = s.tankHit(other.x, other.y, blue.x - other.x, 0, 3, other.id)
  assert.equal(hit.tank.id, blue.id)
  s.hurt(hit.tank, { owner: other.id, kind: "regular" })
  assert.equal(blue.tagProtection, 0)
})
test("Tag ranks active tanks by fewest tags and ends one match including tied results", () => {
  for (const [counts, winner] of [
    [[2, 0, 1], 1],
    [[0, 0, 2], -1],
  ]) {
    const s = boot()
    s.scores.splice(0, 3, ...counts)
    assert.equal(s.objectiveLeader(), winner)
    s.roundClock = 0
    s.stepLocalObjectives(1 / 60)
    assert.equal(s.phase, "roundOver")
    assert.equal(s.localMatchResult.winner, winner)
    assert.deepEqual(
      Array.from(s.localMatchResult.scores.slice(0, 3)),
      counts,
      "ending never awards an extra tag",
    )
  }
  const s = boot()
  s.tanks[0].alive = false
  s.scores[1] = 1
  s.scores[2] = 2
  assert.equal(s.objectiveLeader(), 1)
})
test("Tag bots target the opposing role instead of shooting nearby blue tanks", () => {
  const s = boot(),
    [red, blue, other] = s.tanks
  blue.difficulty = "normal"
  other.x = blue.x + 2
  s.botControl(blue, 1 / 60)
  assert.equal(blue.ai.target, red.id)
  s.botControl(red, 1 / 60)
  assert.notEqual(red.ai.target, red.id)
})
test("online Tag protection ages only the visual copy", () => {
  const s = boot(),
    source = { tagProtection: 2, color: "red" },
    target = {}
  s.applyOnlineTankEffects(target, source, 0.75)
  assert.equal(target.tagProtection, 1.25)
  assert.equal(source.tagProtection, 2)
})
test("Tag protection expires, Starman never destroys tanks, and draws finish the match after the result pause", () => {
  const s = boot(),
    noop = () => {}
  Object.assign(s, {
    fxTime: 0,
    shake: 0,
    localTick: 0,
    localTankActors: Array(8),
    particles: [],
    rings: [],
    pickups: [],
    toastTime: 0,
    uiClock: Infinity,
    spawnClock: Infinity,
    phaseTime: 0,
    liveLocalStats: () => false,
    updateTraces: noop,
    compactLife: (a) => a,
    respawnLocalPlayers: noop,
    advanceGhost: noop,
    humanControl: noop,
    botControl: noop,
    updateBullets: noop,
    gamepadInput: () => null,
    grantPower: noop,
    gameStarted: true,
    finishMatch: (winner) => {
      s.finalWinner = winner
      s.phase = "matchOver"
    },
  })
  vm.runInContext(declaration("wallBetweenCenters") + "\n" + declaration("update"), s)
  s.tanks.forEach((t) => {
    t.human = true
    t.track = 0
  })
  s.tanks[1].tagProtection = 0.01
  s.update(1 / 60)
  assert.equal(s.tanks[1].tagProtection, 0)
  s.tanks[1].tagProtection = 2
  for (let frame = 0; frame < 120; frame++) s.update(1 / 60)
  assert.equal(s.tanks[1].tagProtection, 0)
  s.tanks[0].x = s.tanks[1].x
  s.tanks[0].starmanTime = s.tanks[1].starmanTime = 1
  s.update(1 / 60)
  assert.ok(s.tanks.every((t) => t.alive))
  s.roundClock = 0
  s.update(1 / 60)
  assert.equal(s.phase, "roundOver")
  assert.equal(s.roundWinner, -1)
  s.update(3)
  assert.equal(s.phase, "matchOver")
  assert.equal(s.finalWinner, -1)
})
