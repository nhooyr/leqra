package com.leqra.core

import org.junit.Assert.*
import org.junit.Test

class TagModeTest {
    private fun arena(players: Int = 3) =
        FixedArena(
                RoomRules.localDefaults("tag")
                    .copy(
                        timeLimit = 30,
                        pickupRate = "off",
                        weapons = emptyList(),
                        teamMode = "teams",
                    ),
                "Pilot",
                5,
                players - 1,
                seed = 41,
            )
            .also { game ->
                game.combat.snapshot.tanks.forEach {
                    it.bot = false
                    it.invulnerable = 0.0
                    it.spawnProtected = false
                }
            }

    private fun hit(
        game: FixedArena,
        owner: Int,
        target: Int,
        kind: String = "regular",
        star: Boolean = false,
    ) {
        val index = game.combat.snapshot.tanks.indexOfFirst { it.id == target }
        PracticeArena::class
            .java
            .getDeclaredMethod(
                "hurt",
                Int::class.javaPrimitiveType,
                Int::class.javaPrimitiveType,
                Boolean::class.javaPrimitiveType,
                Int::class.javaPrimitiveType,
                String::class.java,
                Double::class.javaPrimitiveType,
            )
            .apply { isAccessible = true }
            .invoke(game.combat, index, owner, star, 0, kind, 0.0)
    }

    private fun tank(game: FixedArena, id: Int) = game.combat.snapshot.tanks.first { it.id == id }

    private fun start(game: FixedArena) {
        while (game.snapshot.phase == "countdown") game.step(GameInput(), .1)
    }

    @Test
    fun initialItIsUnchargedAndRolesReplaceOnlyMatchColors() {
        val game = arena()
        assertEquals("ffa", game.rules.teamMode)
        assertEquals("tag", game.snapshot.objectives!!.mode)
        assertTrue(game.snapshot.objectives!!.flags.isEmpty())
        assertTrue(game.snapshot.tanks.all { it.score == 0 && it.hp > 0 })
        assertEquals(1, game.snapshot.tanks.count { it.colorIndex == 1 })
        assertEquals(2, game.snapshot.tanks.count { it.colorIndex == 0 })
        assertEquals(game.combat.tagOwner, game.snapshot.objectives!!.owner)
        assertEquals("ffa", RoomRules(teamMode = "teams").selectingMode("tag").teamMode)
        val customized = game.rules.copy(timeLimit = 135)
        assertEquals(135, customized.selectingMode("tag").timeLimit)
        assertEquals(75, customized.restoringModeDefaults().timeLimit)
    }

    @Test
    fun infinityOverlayRetainsFiniteModeWithoutTagCombat() {
        assertTrue(RoomRules.localDefaults("tag").selectingMode("infinity").infinity)
        val rules = RoomRules.localDefaults("tag").copy(infinity = true)
        assertTrue(rules.infinity)
        assertEquals("tag", rules.mode)
        val game = PracticeArena(name = "Pilot", colorIndex = 0, botCount = 1)
        game.configure(rules)
        game.snapshot.tanks.forEach { it.invulnerable = 0.0 }
        PracticeArena::class
            .java
            .getDeclaredMethod(
                "hurt",
                Int::class.javaPrimitiveType,
                Int::class.javaPrimitiveType,
                Boolean::class.javaPrimitiveType,
                Int::class.javaPrimitiveType,
                String::class.java,
                Double::class.javaPrimitiveType,
            )
            .apply { isAccessible = true }
            .invoke(game, 1, 1, false, 0, "laser", 0.0)
        assertEquals(0, game.snapshot.tanks[1].hp)
    }

    @Test
    fun transferUsesImpactTimeRolesAndBlueHitsCancelProtection() {
        val game = arena()
        val original = game.combat.tagOwner
        val blues = game.snapshot.tanks.filter { it.id != original }.map { it.id }
        hit(game, original, blues[0])
        assertEquals(blues[0], game.combat.tagOwner)
        assertEquals(1, game.snapshot.tanks.first { it.id == blues[0] }.score)
        tank(game, blues[1]).tagProtection = 2.0
        hit(game, original, blues[1])
        assertEquals(0.0, tank(game, blues[1]).tagProtection, 0.0)
        assertEquals(blues[0], game.combat.tagOwner)
        assertEquals(0, game.snapshot.tanks.first { it.id == blues[1] }.score)
        hit(game, original, blues[0])
        assertEquals(2.0, tank(game, original).tagProtection, 0.0)
        hit(game, blues[1], original)
        assertEquals(0.0, tank(game, original).tagProtection, 0.0)
        assertTrue(game.snapshot.tanks.all { it.hp > 0 })
    }

    @Test
    fun blueCancellationPrecedesImmunityAndDoesNotConsumeShield() {
        val game = arena()
        val blues = game.snapshot.tanks.filter { it.id != game.combat.tagOwner }.map { it.id }
        val target =
            tank(game, blues[1]).apply {
                tagProtection = 2.0
                invulnerable = 2.0
                starmanTime = 2.0
                shield = 2.0
                shieldCharges = 2
            }
        hit(game, blues[0], target.id)
        assertEquals(0.0, target.tagProtection, 0.0)
        assertEquals(2, target.shieldCharges)
        assertEquals(2.0, target.invulnerable, 0.0)
        assertTrue(target.hp > 0)
    }

    @Test
    fun oppositeRolesRespectImmunityProtectionAndNormalShield() {
        val game = arena()
        val owner = game.combat.tagOwner
        val target = game.combat.snapshot.tanks.first { it.id != owner }
        target.invulnerable = 1.0
        hit(game, owner, target.id)
        target.invulnerable = 0.0
        target.starmanTime = 1.0
        hit(game, owner, target.id)
        target.starmanTime = 0.0
        target.tagProtection = 1.0
        hit(game, owner, target.id)
        assertEquals(owner, game.combat.tagOwner)
        target.tagProtection = 0.0
        target.shield = 5.0
        target.shieldCharges = 1
        hit(game, owner, target.id)
        assertEquals(owner, game.combat.tagOwner)
        assertEquals(0, target.shieldCharges)
        target.invulnerable = 0.0
        hit(game, owner, target.id)
        assertEquals(target.id, game.combat.tagOwner)
        assertTrue(game.snapshot.tanks.all { it.hp > 0 })
    }

    @Test
    fun protectionExpiresAfterTwoSecondsOfPlay() {
        val game = arena(2)
        start(game)
        val owner = game.combat.tagOwner
        val target = game.snapshot.tanks.first { it.id != owner }.id
        hit(game, target, owner)
        repeat(19) { game.step(GameInput(), .1) }
        assertTrue(tank(game, target).tagProtection > 0)
        game.step(GameInput(), .1)
        assertEquals(0.0, tank(game, target).tagProtection, 1e-9)
        hit(game, target, owner)
        repeat(120) { game.step(GameInput(), 1.0 / 60) }
        assertEquals(0.0, tank(game, target).tagProtection, 0.0)
    }

    @Test
    fun allDamageKindsAndStarmanRemainNonlethal() {
        for (kind in
            listOf(
                "regular",
                "rapid",
                "scatter",
                "homing",
                "grenade",
                "cannon",
                "laser",
                "starman",
            )) {
            val game = arena(2)
            val owner = game.combat.tagOwner
            val target = game.snapshot.tanks.first { it.id != owner }.id
            if (kind == "starman")
                tank(game, target).apply {
                    shield = 5.0
                    shieldCharges = 1
                }
            hit(game, owner, target, kind, kind == "starman")
            assertEquals(kind, target, game.combat.tagOwner)
            assertTrue(kind, game.snapshot.tanks.all { it.hp > 0 })
        }
    }

    @Test
    fun actualLaserCanCancelBlueProtectionThroughSpawnImmunity() {
        val game =
            PracticeArena(
                name = "Blue",
                colorIndex = 0,
                botCount = 2,
                world = ArenaWorld(840.0, 840.0, 10, 10),
            )
        game.configure(RoomRules.localDefaults("tag"))
        game.tagOwner = 3
        game.snapshot.tanks.forEach {
            it.bot = false
            it.spawnProtected = false
            it.invulnerable = 0.0
        }
        game.snapshot.tanks[0].apply {
            x = 100.0
            y = 100.0
            angle = 0.0
            PracticeArena.applyPower(this, "laser")
        }
        game.snapshot.tanks[1].apply {
            x = 200.0
            y = 100.0
            tagProtection = 2.0
            invulnerable = 2.0
            shield = 5.0
            shieldCharges = 2
        }
        game.snapshot.tanks[2].apply {
            x = 700.0
            y = 700.0
        }
        game.step(GameInput(fire = true), 1.0 / 60)
        assertEquals(0.0, game.snapshot.tanks[1].tagProtection, 0.0)
        assertEquals(2, game.snapshot.tanks[1].shieldCharges)
        assertTrue(game.snapshot.tanks.all { it.hp > 0 })
    }

    @Test
    fun lowestCountWinsAndTiedClockStillFinishesOneMatch() {
        val game = arena()
        val original = game.combat.tagOwner
        val blues = game.snapshot.tanks.filter { it.id != original }.map { it.id }
        hit(game, original, blues[0])
        hit(game, blues[0], blues[1])
        start(game)
        repeat(300) { game.step(GameInput(), .1) }
        assertEquals("roundOver", game.snapshot.phase)
        assertEquals(original, game.snapshot.winner)
        assertEquals(0, game.snapshot.tanks.first { it.id == original }.score)
        repeat(21) { game.step(GameInput(), .1) }
        assertEquals("matchOver", game.snapshot.phase)
        assertEquals(1, game.snapshot.round)

        val tied = arena(2)
        start(tied)
        repeat(321) { tied.step(GameInput(), .1) }
        assertEquals("matchOver", tied.snapshot.phase)
        assertEquals(-1, tied.snapshot.winner)
        assertTrue(tied.snapshot.tanks.all { it.score == 0 })
    }

    @Test
    fun deadlineDoesNotSimulatePastRemainingTimeOrSelectRemovedTanks() {
        fun setClock(game: FixedArena, value: Double) {
            FixedArena::class
                .java
                .getDeclaredField("clock")
                .apply { isAccessible = true }
                .setDouble(game, value)
        }
        val game = arena()
        start(game)
        val blue = game.combat.snapshot.tanks.first { it.id != game.combat.tagOwner }
        blue.tagProtection = 1.0
        setClock(game, .02)
        game.step(GameInput(), .1)
        assertEquals(.98, blue.tagProtection, 1e-9)
        assertEquals("roundOver", game.snapshot.phase)

        val expired = arena(2)
        start(expired)
        val remaining = expired.combat.snapshot.tanks.first()
        remaining.tagProtection = 1.0
        expired.combat.snapshot.tanks.last().hp = 0
        setClock(expired, 0.0)
        expired.step(GameInput(fire = true), .1)
        assertEquals(1.0, remaining.tagProtection, 0.0)
        assertEquals(remaining.id, expired.snapshot.winner)
        assertEquals(0, expired.combat.snapshot.tick)
    }
}
