package com.leqra.android

import android.graphics.RectF
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.leqra.android.render.NativeArenaView
import com.leqra.core.ArenaWorld
import com.leqra.core.GameInput
import com.leqra.core.PracticeArena
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DirectAimPriorityTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    private data class Finger(val id: Int, val x: Float, val y: Float)

    private val aim = Finger(1, 200f, 170f)
    private val fire = Finger(2, 480f, 700f)
    private val stick = Finger(3, 130f, 700f)

    private fun withView(test: (NativeArenaView) -> Unit) {
        instrumentation.runOnMainSync {
            val view = NativeArenaView(instrumentation.targetContext)
            fun coordinate(name: String, value: Float) {
                NativeArenaView::class
                    .java
                    .getDeclaredField(name)
                    .apply { isAccessible = true }
                    .setFloat(view, value)
            }
            try {
                for (name in listOf("primaryViewport", "controlViewport")) {
                    val viewport =
                        NativeArenaView::class.java.getDeclaredField(name).run {
                            isAccessible = true
                            get(view) as RectF
                        }
                    viewport.set(0f, 0f, 600f, 800f)
                }
                coordinate("aimTankX", 200f)
                coordinate("aimTankY", 200f)
                coordinate("stickX", 100f)
                coordinate("stickY", 700f)
                coordinate("fireX", 450f)
                coordinate("fireY", 700f)
                test(view)
            } finally {
                view.release()
            }
        }
    }

    private fun touch(view: NativeArenaView, action: Int, vararg fingers: Finger) {
        val density = view.resources.displayMetrics.density
        val properties =
            fingers
                .map { finger ->
                    MotionEvent.PointerProperties().apply {
                        id = finger.id
                        toolType = MotionEvent.TOOL_TYPE_FINGER
                    }
                }
                .toTypedArray()
        val positions =
            fingers
                .map { finger ->
                    MotionEvent.PointerCoords().apply {
                        x = finger.x * density
                        y = finger.y * density
                        pressure = 1f
                        size = 1f
                    }
                }
                .toTypedArray()
        val now = SystemClock.uptimeMillis()
        val event =
            MotionEvent.obtain(
                now,
                now,
                action,
                fingers.size,
                properties,
                positions,
                0,
                0,
                1f,
                1f,
                0,
                0,
                InputDevice.SOURCE_TOUCHSCREEN,
                0,
            )
        try {
            assertTrue(view.onTouchEvent(event))
        } finally {
            event.recycle()
        }
    }

    private fun north(input: GameInput, firing: Boolean) {
        assertTrue(input.snapAim)
        assertTrue(input.aimOnly)
        assertEquals(0.0, input.stickX, 0.0)
        assertEquals(-1.0, input.stickY, 0.0)
        assertEquals(0.0, input.aimX, 0.0)
        assertEquals(0.0, input.aimY, 0.0)
        assertEquals(firing, input.fire)
    }

    private fun firstProjectileTravelsNorth(input: GameInput) {
        val game =
            PracticeArena(
                name = "Pilot",
                colorIndex = 0,
                botCount = 0,
                world = ArenaWorld(840.0, 840.0, 10, 10),
            )
        game.snapshot.tanks.first().apply {
            x = 420.0
            y = 420.0
            angle = 0.0
            spawnProtected = false
            invulnerable = 0.0
        }
        game.step(input, 1.0 / 60)
        val bullet = game.snapshot.bullets.single()
        assertTrue("The first projectile uses the selected direct aim", bullet.vy < 0)
        assertEquals(0.0, bullet.vx, 1e-9)
    }

    @Test
    fun releasedDirectAimControlsTheFirstFirePress() = withView { view ->
        touch(view, MotionEvent.ACTION_DOWN, aim)
        touch(view, MotionEvent.ACTION_UP, aim)
        touch(view, MotionEvent.ACTION_DOWN, fire)
        north(view.input, true)
        firstProjectileTravelsNorth(view.input.copy())
    }

    @Test
    fun directAimOwnsHeldDraggedAndCancelledFireAfterFingerLifts() = withView { view ->
        touch(view, MotionEvent.ACTION_DOWN, aim)
        touch(view, MotionEvent.ACTION_POINTER_DOWN or (1 shl 8), aim, fire)
        north(view.input, true)
        firstProjectileTravelsNorth(view.input.copy())
        touch(view, MotionEvent.ACTION_POINTER_UP, aim, fire)
        touch(view, MotionEvent.ACTION_MOVE, fire.copy(x = 420f, y = 730f))
        north(view.input, true)
        for ((name, expected) in listOf("fireCrosshairX" to 0f, "fireCrosshairY" to -24f)) {
            val value =
                NativeArenaView::class.java.getDeclaredField(name).run {
                    isAccessible = true
                    getFloat(view)
                }
            assertEquals(expected, value, 0f)
        }
        touch(view, MotionEvent.ACTION_CANCEL, fire)
        north(view.input, false)
        touch(view, MotionEvent.ACTION_DOWN, fire)
        north(view.input, true)
        touch(view, MotionEvent.ACTION_UP, fire)
        north(view.input, false)
        view.resetControls()
        assertFalse(view.input.snapAim)
        assertEquals(0.0, view.input.stickY, 0.0)
    }

    @Test
    fun directAimTakesOverFireAlreadyHeldAndActiveAimCancellationClearsIt() = withView { view ->
        touch(view, MotionEvent.ACTION_DOWN, fire)
        assertEquals(1.0, view.input.aimX, 0.0)
        touch(view, MotionEvent.ACTION_POINTER_DOWN or (1 shl 8), fire, aim)
        north(view.input, true)
        firstProjectileTravelsNorth(view.input.copy())
        touch(view, MotionEvent.ACTION_MOVE, fire.copy(y = 730f), aim)
        north(view.input, true)
        touch(view, MotionEvent.ACTION_POINTER_UP, fire, aim)
        north(view.input, false)
        touch(view, MotionEvent.ACTION_CANCEL, aim)
        assertFalse(view.input.snapAim)
        assertEquals(0.0, view.input.stickY, 0.0)
    }

    @Test
    fun joystickKeyboardAndFreshMouseCanReplaceLatchedDirectAim() = withView { view ->
        fun latch() {
            view.resetControls()
            touch(view, MotionEvent.ACTION_DOWN, aim)
            touch(view, MotionEvent.ACTION_UP, aim)
            north(view.input, false)
        }
        latch()
        touch(view, MotionEvent.ACTION_DOWN, stick)
        assertFalse(view.input.snapAim)
        assertFalse(view.input.aimOnly)
        assertTrue(view.input.stickX > .1)
        touch(view, MotionEvent.ACTION_UP, stick)
        touch(view, MotionEvent.ACTION_DOWN, fire.copy(y = 730f))
        assertFalse(view.input.snapAim)
        assertTrue(view.input.aimY > .1)
        latch()
        view.onKeyDown(
            KeyEvent.KEYCODE_DPAD_UP,
            KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_UP),
        )
        assertFalse(view.input.snapAim)
        assertTrue(view.input.forward)
        latch()
        val now = SystemClock.uptimeMillis()
        val mouse = MotionEvent.obtain(now, now, MotionEvent.ACTION_HOVER_MOVE, 400f, 400f, 0)
        mouse.source = InputDevice.SOURCE_MOUSE
        try {
            assertTrue(view.onGenericMotionEvent(mouse))
        } finally {
            mouse.recycle()
        }
        assertFalse(view.input.snapAim)
        assertEquals(0.0, view.input.stickY, 0.0)
    }
}
