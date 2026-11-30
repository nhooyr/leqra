package com.leqra.android.network

import com.leqra.core.GamePalette
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class TagDecoderTest {
    @Test
    fun infinityOverlayCanRetainTagAsItsFiniteMode() {
        val rules =
            ProtocolJson.roomRules(
                JSONObject().put("mode", "tag").put("infinity", true).put("teamMode", "teams"),
            )
        assertTrue(rules.infinity)
        assertEquals("tag", rules.mode)
        assertEquals("teams", rules.teamMode)
    }

    @Test
    fun fixedTagStateKeepsRolesProtectionAndAscendingIts() {
        val packet =
            JSONObject()
                .put("type", "state")
                .put("tick", 1)
                .put("phase", "playing")
                .put("rules", JSONObject().put("mode", "tag").put("teamMode", "teams"))
                .put(
                    "objectives",
                    JSONObject().put("mode", "tag").put("owner", 1).put("flags", JSONArray()),
                )
                .put("scores", JSONArray(listOf(0, 3, 0)))
                .put(
                    "tanks",
                    JSONArray()
                        .put(
                            JSONObject()
                                .put("id", 1)
                                .put("alive", true)
                                .put("name", "Red")
                                .put("color", GamePalette.colors[1]),
                        )
                        .put(
                            JSONObject()
                                .put("id", 2)
                                .put("alive", true)
                                .put("name", "Blue")
                                .put("color", GamePalette.colors[0])
                                .put("tagProtection", 1.5),
                        ),
                )
                .put("bullets", JSONArray())
        val state = SnapshotDecoder().decode(packet)
        assertEquals("tag", state.rules!!.mode)
        assertEquals("ffa", state.rules!!.teamMode)
        assertFalse(state.rules!!.infinity)
        assertEquals(1, state.objectives!!.owner)
        assertEquals(listOf(2, 1), state.leaderboard.map { it.id })
        assertEquals(1.5, state.tanks[1].tagProtection, 0.0)
        assertEquals(0.0, state.tanks[0].tagProtection, 0.0)
        assertEquals(listOf(1, 0), state.tanks.map { it.colorIndex })
    }
}
