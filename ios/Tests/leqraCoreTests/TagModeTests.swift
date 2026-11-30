import Foundation
import XCTest

@testable import leqraCore

final class TagModeTests: XCTestCase {
    private func arena(it: Int = 1, weapon: String = "") -> PracticeArena {
        let world = ArenaWorld(width: 840, height: 672, cols: 10, rows: 8)
        let arena = PracticeArena(
            name: "BLUE", colorIndex: 6, botCount: 0, world: world,
            initialTanks: [
                ArenaTank(id: 1, name: "ONE", x: 100, y: 100),
                ArenaTank(id: 2, name: "TWO", x: 160, y: 100, angle: .pi),
                ArenaTank(id: 3, name: "THREE", x: 400, y: 300),
            ], secondaryPlayer: NativeSeatSpec(kind: "local", name: "TWO", colorIndex: 5))
        var rules = RoomRules.modeDefaults("tag")
        rules.pickupRate = "off"
        arena.configure(rules: rules)
        arena.setTagOwner(it)
        if !weapon.isEmpty { PracticeArena.applyPower(tank: &arena.snapshot.tanks[0], kind: weapon) }
        return arena
    }

    func testTagRulesNormalizeTeamsAndKeepDefaultTimer() throws {
        let defaults = RoomRules.modeDefaults("tag")
        XCTAssertTrue(defaults.isTag)
        XCTAssertEqual(defaults.timeLimit, 75)
        XCTAssertEqual(defaults.teamMode, "ffa")
        var teams = RoomRules.modeDefaults("ctf")
        teams.timeLimit = 600
        XCTAssertEqual(teams.selectingMode("tag").teamMode, "ffa")
        var customized = defaults
        customized.timeLimit = 173
        customized.teamMode = "teams"
        XCTAssertEqual(customized.selectingMode("tag").timeLimit, 173)
        XCTAssertEqual(customized.selectingMode("tag").teamMode, "ffa")
        let decoded = try JSONDecoder().decode(
            RoomRules.self,
            from: Data(#"{"mode":"tag","infinity":false,"teamMode":"teams","timeLimit":5}"#.utf8))
        XCTAssertTrue(decoded.isTag)
        XCTAssertEqual(decoded.timeLimit, 30)
        XCTAssertEqual(decoded.teamMode, "ffa")
        let overlay = try JSONDecoder().decode(
            RoomRules.self, from: Data(#"{"mode":"tag","infinity":true,"teamMode":"teams"}"#.utf8))
        XCTAssertTrue(overlay.infinity)
        XCTAssertFalse(overlay.isTag)
        XCTAssertEqual(overlay.teamMode, "teams")
        XCTAssertFalse(defaults.selectingMode("infinity", remembered: defaults).isTag)
        XCTAssertEqual(try JSONDecoder().decode(ArenaTank.self, from: Data("{}".utf8)).tagProtection, 0)
    }

    func testInitialRandomItIsUnchargedAndRolePaintDoesNotFollowPreferences() {
        var owners = Set<Int>()
        for seed in UInt32(1)...12 {
            var rules = RoomRules.modeDefaults("tag")
            rules.teamMode = "teams"
            let match = FixedArena(rules: rules, name: "ONE", colorIndex: 6, botCount: 3, seed: seed)
            let state = match.snapshot
            let owner = state.objectives!.owner
            owners.insert(owner)
            XCTAssertTrue(state.tanks.contains { $0.id == owner && $0.hp > 0 })
            XCTAssertTrue(state.tanks.allSatisfy { $0.score == 0 && $0.team == 0 })
            XCTAssertEqual(state.tanks.filter { $0.colorIndex == 1 }.map(\.id), [owner])
            XCTAssertTrue(state.tanks.filter { $0.id != owner }.allSatisfy { $0.colorIndex == 0 })
            match.configurePilot(id: 1, name: "RENAMED", colorIndex: 4, team: 2)
            XCTAssertEqual(match.snapshot.tanks[0].colorIndex, owner == 1 ? 1 : 0)
            XCTAssertEqual(match.snapshot.tanks[0].team, 0)
        }
        XCTAssertGreaterThan(owners.count, 1)
    }

    func testEveryProjectileTransfersItWithoutKillingOrScoringTheShooter() {
        for weapon in ["", "rapid", "scatter", "homing", "grenade", "laser", "cannon"] {
            let game = arena(weapon: weapon)
            game.step(input: GameInput(fire: true), dt: 0.1)
            XCTAssertEqual(game.tagOwner, 2, weapon)
            XCTAssertEqual(game.snapshot.tanks[1].score, 1, weapon)
            XCTAssertEqual(game.snapshot.tanks[0].score, 0, weapon)
            XCTAssertTrue(game.snapshot.tanks.allSatisfy { $0.hp == 1 && $0.respawnTime == 0 }, weapon)
            XCTAssertEqual(game.snapshot.tanks.map(\.colorIndex), [0, 1, 0], weapon)
        }
    }

    func testPiercingContactsUseTheRoleAtEachImpact() {
        let game = arena(weapon: "cannon")
        game.snapshot.tanks[2].x = 200
        game.snapshot.tanks[2].y = 100
        game.snapshot.tanks[2].tagProtection = 2
        game.step(input: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 2)
        XCTAssertEqual(game.snapshot.tanks.map(\.score), [0, 1, 0])
        XCTAssertEqual(game.snapshot.tanks[2].tagProtection, 0)
    }

    func testBlueHitsItForProtectionAndRedCannotTagUntilExactExpiry() {
        let game = arena(it: 2)
        game.step(input: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 2)
        XCTAssertEqual(game.snapshot.tanks[0].tagProtection, 2)
        XCTAssertTrue(game.snapshot.tanks.allSatisfy { $0.score == 0 })
        game.step(input: GameInput(), secondaryInput: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 2)
        XCTAssertEqual(game.snapshot.tanks[0].tagProtection, 1.9, accuracy: 1e-9)
        for _ in 0..<4 { game.step(input: GameInput(), dt: 0.1) }
        game.snapshot.tanks[0].tagProtection = 0.100001
        game.step(input: GameInput(), secondaryInput: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 2)
        for _ in 0..<4 { game.step(input: GameInput(), dt: 0.1) }
        game.snapshot.tanks[0].tagProtection = 0.1
        game.step(input: GameInput(), secondaryInput: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 1)
        XCTAssertEqual(game.snapshot.tanks[0].score, 1)
    }

    func testBlueHitsClearOnlyTheOtherBlueTankProtectionBeforeImmunity() {
        let game = arena(it: 3)
        game.snapshot.tanks[1].tagProtection = 2
        game.snapshot.tanks[1].invulnerable = 5
        game.snapshot.tanks[1].starmanTime = 5
        game.snapshot.tanks[1].shield = 5
        game.snapshot.tanks[1].shieldCharges = 2
        game.step(input: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.snapshot.tanks[1].tagProtection, 0)
        XCTAssertEqual(game.snapshot.tanks[1].shieldCharges, 2)
        XCTAssertGreaterThan(game.snapshot.tanks[1].invulnerable, 0)
        XCTAssertEqual(game.tagOwner, 3)
        XCTAssertTrue(game.snapshot.tanks.allSatisfy { $0.hp == 1 && $0.score == 0 })
    }

    func testOppositeRolesRespectShieldSpawnProtectionAndStarman() {
        for kind in ["shield", "spawn", "starman", "tag"] {
            let game = arena()
            switch kind {
            case "shield":
                game.snapshot.tanks[1].shield = 5
                game.snapshot.tanks[1].shieldCharges = 2
            case "spawn":
                game.snapshot.tanks[1].spawnProtected = true
                game.snapshot.tanks[1].invulnerable = 5
            case "starman":
                PracticeArena.applyPower(tank: &game.snapshot.tanks[1], kind: "starman")
            default: game.snapshot.tanks[1].tagProtection = 2
            }
            game.step(input: GameInput(fire: true), dt: 0.1)
            XCTAssertEqual(game.tagOwner, 1, kind)
            XCTAssertEqual(game.snapshot.tanks[1].score, 0, kind)
            XCTAssertEqual(game.snapshot.tanks[1].hp, 1, kind)
            if kind == "shield" { XCTAssertEqual(game.snapshot.tanks[1].shieldCharges, 1) }
        }
    }

    func testStarmanContactUsesNonlethalTagRulesAndStillBypassesShield() {
        let game = arena()
        game.snapshot.tanks[1].x = 130
        game.snapshot.tanks[1].shield = 5
        game.snapshot.tanks[1].shieldCharges = 2
        PracticeArena.applyPower(tank: &game.snapshot.tanks[0], kind: "starman")
        game.step(input: GameInput(), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 2)
        XCTAssertEqual(game.snapshot.tanks[1].score, 1)
        XCTAssertEqual(game.snapshot.tanks[1].shieldCharges, 2)
        XCTAssertTrue(game.snapshot.tanks.allSatisfy { $0.hp == 1 })
    }

    func testTimerClampsLastSimulationStepAndEndsWithLowestScoreOrDraw() {
        for tied in [false, true] {
            var rules = RoomRules.modeDefaults("tag")
            rules.timeLimit = 30
            rules.scoreTarget = 1
            rules.pickupRate = "off"
            let game = FixedArena(rules: rules, name: "ONE", colorIndex: 5, botCount: 2, seed: 42)
            game.combat.botsStationary = true
            for _ in 0..<30 { game.step(input: GameInput(), dt: 0.1) }
            XCTAssertEqual(game.snapshot.phase, "playing")
            game.combat.snapshot.tanks[0].score = 5
            game.combat.snapshot.tanks[1].score = 1
            game.combat.snapshot.tanks[2].score = tied ? 1 : 3
            for _ in 0..<428 { game.step(input: GameInput(), dt: 0.07) }
            XCTAssertEqual(game.snapshot.phase, "playing")
            game.combat.snapshot.tanks[0].tagProtection = 2
            game.step(input: GameInput(), dt: 0.1)
            XCTAssertEqual(game.snapshot.roundClock, 0)
            XCTAssertEqual(game.snapshot.phase, "roundOver")
            XCTAssertEqual(game.snapshot.winner, tied ? -1 : 2)
            XCTAssertEqual(game.snapshot.tanks[0].tagProtection, 1.96, accuracy: 1e-8)
            XCTAssertEqual(game.snapshot.leaderboard.first?.id, 2)
            for _ in 0..<20 { game.step(input: GameInput(), dt: 0.1) }
            XCTAssertEqual(game.snapshot.phase, "matchOver")
            XCTAssertEqual(game.snapshot.round, 1)
        }
    }

    func testOnlineTagRoleProtectionAndAscendingCountsSurviveNormalization() throws {
        let data = Data(
            ##"{"phase":"playing","rules":{"mode":"tag"},"scores":[0,5,1],"objectives":{"mode":"tag","owner":2,"flags":[]},"tanks":[{"id":1,"name":"BLUE","alive":true,"color":"#d2f65a","tagProtection":1.75},{"id":2,"name":"RED","alive":true,"color":"#ff9679"}],"bullets":[]}"##
                .utf8)
        let normalized = try SnapshotDecoder.normalized(data: data, previousWorld: nil)
        let state = try JSONDecoder().decode(ArenaSnapshot.self, from: normalized.data)
        XCTAssertEqual(state.objectives?.owner, 2)
        XCTAssertEqual(state.tanks.map(\.colorIndex), [0, 1])
        XCTAssertEqual(state.tanks[0].tagProtection, 1.75)
        XCTAssertEqual(state.leaderboard.map(\.id), [2, 1])
        XCTAssertEqual(state.leaderboard.map(\.score), [1, 5])
        let encoded = try JSONEncoder().encode(state.tanks[0])
        XCTAssertEqual(try JSONDecoder().decode(ArenaTank.self, from: encoded).tagProtection, 1.75)
    }

    func testRemovingItAssignsAnUnchargedLivingReplacement() {
        let game = FixedArena(rules: .modeDefaults("tag"), name: "ONE", colorIndex: 6, botCount: 2, seed: 42)
        game.combat.botsStationary = true
        for _ in 0..<30 { game.step(input: GameInput(), dt: 0.1) }
        let previous = game.snapshot.objectives!.owner
        game.combat.snapshot.tanks.removeAll { $0.id == previous }
        game.step(input: GameInput(), dt: 0.1)
        let owner = game.snapshot.objectives!.owner
        XCTAssertNotEqual(owner, previous)
        XCTAssertTrue(game.snapshot.tanks.contains { $0.id == owner && $0.hp > 0 })
        XCTAssertTrue(game.snapshot.tanks.allSatisfy { $0.score == 0 })
    }

    func testDeadShooterCannotTransferItWithAnEarlierProjectile() {
        let game = arena()
        game.respawnsEnabled = false
        game.step(input: GameInput(fire: true), dt: 0.01)
        game.snapshot.tanks[0].hp = 0
        game.step(input: GameInput(), dt: 0.1)
        XCTAssertEqual(game.tagOwner, 1)
        XCTAssertEqual(game.snapshot.tanks[1].score, 0)
        XCTAssertFalse(game.snapshot.leaderboard.contains { $0.id == 1 })
    }

    func testInfinityOverlayDisablesPriorTagCombat() {
        let game = arena()
        var rules = RoomRules.modeDefaults("tag")
        rules.infinity = true
        game.configure(rules: rules)
        XCTAssertNil(game.tagOwner)
        XCTAssertNil(game.snapshot.objectives)
        game.step(input: GameInput(fire: true), dt: 0.1)
        XCTAssertEqual(game.snapshot.tanks[1].hp, 0)
    }

    func testBotsPursueBlueOrEvadeItWhileAimingAtTheOppositeRole() {
        for it in [1, 2] {
            let game = arena(it: it)
            game.snapshot.tanks.removeLast()
            game.snapshot.tanks[0].bot = true
            game.snapshot.tanks[0].difficulty = "dumb"
            game.snapshot.tanks[0].x = 300
            game.snapshot.tanks[0].angle = it == 1 ? 0 : .pi
            game.snapshot.tanks[1].x = 450
            game.step(input: GameInput(), dt: 0.1)
            XCTAssertEqual(game.snapshot.tanks[0].angle, 0, accuracy: 1e-9)
            if it == 1 {
                XCTAssertGreaterThan(game.snapshot.tanks[0].x, 300)
            } else {
                XCTAssertLessThan(game.snapshot.tanks[0].x, 300)
            }
        }
    }

    @MainActor
    func testLiveTagTransfersThroughNativeWebSocket() async throws {
        guard let address = ProcessInfo.processInfo.environment["LEQRA_TAG_TEST_SERVER"],
            let base = URL(string: address)
        else {
            throw XCTSkip("Set LEQRA_TAG_TEST_SERVER to the disposable Tag fixture server.")
        }
        let client = NetworkClient()
        defer { client.disconnect() }
        var room: RoomInfo?
        var welcome: NetworkWelcome?
        var state: ArenaSnapshot?
        var errors: [String] = []
        client.onEvent = { event in
            switch event {
            case .room(let value): room = value
            case .welcome(let value): welcome = value
            case .state(let value): state = value
            case .error(let value): errors.append(value)
            default: break
            }
        }
        func waitFor(_ condition: () -> Bool) async throws {
            let deadline = Date().addingTimeInterval(12)
            while !condition() && errors.isEmpty && Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            XCTAssertTrue(errors.isEmpty, errors.joined(separator: ", "))
            guard condition() else { throw GameNetworkError.timeout }
        }
        client.connectRoom(baseURL: base, name: "TAG " + UUID().uuidString.prefix(8))
        try await waitFor { room != nil && welcome != nil }
        let id = try XCTUnwrap(welcome?.id)
        client.send(.add(kind: "bot", name: "TAG TARGET", difficulty: "easy"))
        try await waitFor { (room?.players.count ?? 0) >= 2 }
        client.send(.rules(RoomRules.modeDefaults("tag")))
        try await waitFor { room?.rules.isTag == true }
        client.send(.start)
        try await waitFor { state?.objectives?.mode == "tag" }
        func fixture(_ action: String) async throws {
            var request = URLRequest(url: base.appendingPathComponent("_fixture/tag"))
            request.httpMethod = "POST"
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONSerialization.data(withJSONObject: [
                "code": try XCTUnwrap(room?.code), "owner": id, "player": id, "action": action,
            ])
            let (_, response) = try await URLSession.shared.data(for: request)
            XCTAssertEqual((response as? HTTPURLResponse)?.statusCode, 200)
        }
        try await fixture("setup")
        try await fixture("laser")
        try await waitFor { state?.tanks.first(where: { $0.id == id })?.power == "laser" }
        client.sendInput(GameInput(seq: 1, fire: true, aimX: 1))
        try await waitFor { state?.objectives?.owner != id && state?.tanks.contains { $0.score > 0 } == true }
        client.sendInput(GameInput(seq: 2))
        let tagged = try XCTUnwrap(state)
        let owner = try XCTUnwrap(tagged.objectives?.owner)
        XCTAssertTrue(tagged.tanks.allSatisfy { $0.hp == 1 })
        XCTAssertTrue(tagged.tanks.allSatisfy { $0.colorIndex == ($0.id == owner ? 1 : 0) })
        XCTAssertEqual(tagged.tanks.first { $0.id == owner }?.score, 1)
        try await waitFor { state?.tanks.first(where: { $0.id == id })?.ack == 2 }
        client.sendInput(GameInput(seq: 3, fire: true, aimX: 1))
        try await waitFor { (state?.tanks.first(where: { $0.id == id })?.tagProtection ?? 0) > 0 }
        client.sendInput(GameInput(seq: 4))
        try await fixture("end")
        try await waitFor { state?.phase == "roundOver" || state?.phase == "matchOver" }
        XCTAssertEqual(state?.winner, id)
    }
}
