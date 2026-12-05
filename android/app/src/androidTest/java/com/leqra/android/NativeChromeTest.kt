package com.leqra.android

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.RectF
import android.view.View
import android.widget.ImageButton
import android.widget.TextView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.leqra.android.NativeStyle.dp
import com.leqra.core.ArenaSnapshot
import com.leqra.core.ArenaTank
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NativeChromeTest {
    private val instrumentation
        get() = InstrumentationRegistry.getInstrumentation()

    @Test
    fun systemAnrRecoveryNeverDismissesTheGameDialog() {
        val title = Regex(SYSTEM_ANR_TITLE_PATTERN)
        for (name in listOf("System UI", "Quickstep", "Launcher", "Launcher3")) {
            assertTrue(title.matches("$name isn't responding"))
            assertTrue(title.matches("$name isn’t responding"))
        }
        for (other in
            listOf(
                "leqra isn't responding",
                "leqra isn’t responding",
                "Other app isn't responding",
                "Quickstep keeps stopping",
                "leqra System UI isn't responding",
            )) {
            assertFalse(other, title.matches(other))
        }
    }

    @Test
    fun compactHeaderVersionBadgeCombinesTheGitHubMarkAndReleaseNumber() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            var openedGitHub = false
            val header = NativeGameHeader(context, { openedGitHub = true }, {}, {})
            header.display(false, 360f, false, false, roomCode = "PARITY")
            layout(header, context.dp(360), context.dp(54))

            val badge =
                (0 until header.childCount)
                    .map(header::getChildAt)
                    .filterIsInstance<TextView>()
                    .single { it.contentDescription == "View leqra on GitHub" }
            val mark = requireNotNull(badge.compoundDrawablesRelative[0])
            assertEquals(BuildConfig.VERSION_NAME, badge.text.toString())
            assertEquals(context.dp(17), mark.intrinsicWidth)
            assertTrue(badge.performClick())
            assertTrue(openedGitHub)
        }
    }

    @Test
    fun compactRoomHeaderFitsSidebarBesideControlsAndKeepsTheVersion() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            var openedSidebar = false
            val header =
                NativeGameHeader(context, {}, {}, {}, openSidebar = { openedSidebar = true })
            header.display(false, 400f, false, false, roomCode = "PARITY")
            layout(header, context.dp(400), context.dp(54))
            val views = (0 until header.childCount).map(header::getChildAt)
            val sidebar = views.single { it.contentDescription == "Open sidebar" }
            val controls = views.single { it.contentDescription == "Controls" }
            val badge =
                views.filterIsInstance<TextView>().single {
                    it.contentDescription == "View leqra on GitHub"
                }
            assertEquals(header, sidebar.parent)
            assertEquals(controls.left, sidebar.right)
            assertTrue(
                "Controls stays within the compact header",
                controls.right <= header.width - header.paddingRight,
            )
            assertEquals(BuildConfig.VERSION_NAME, badge.text.toString())
            assertTrue(sidebar.performClick())
            assertTrue(openedSidebar)
        }
    }

    @Test
    fun narrowHeadersFitAllActionsAtLargerTextSize() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            for (widthDp in listOf(320, 375, 390, 430)) {
                for (roomCode in listOf(null, "PARITY")) {
                    val header = NativeGameHeader(context, {}, {}, {}, openSidebar = {})
                    header.display(false, widthDp.toFloat(), false, false, roomCode = roomCode)
                    layout(header, context.dp(widthDp), context.dp(54))
                    for (index in 0 until header.childCount) {
                        val child = header.getChildAt(index)
                        if (child.visibility != View.VISIBLE) continue
                        assertTrue(
                            "Header action fits at ${widthDp}dp with room $roomCode",
                            child.right <= header.width - header.paddingRight,
                        )
                        if (child !is TextView || child.text.isEmpty()) continue
                        val contentWidth =
                            child.width - child.compoundPaddingLeft - child.compoundPaddingRight
                        assertEquals(
                            "Header label fits one line at ${widthDp}dp",
                            1,
                            child.lineCount,
                        )
                        assertTrue(child.layout.getLineWidth(0) <= contentWidth + 1)
                    }
                }
            }
        }
    }

    @Test
    fun statusPanelHasMatchingTopAndBottomBorders() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            for (stacked in listOf(false, true)) {
                val status =
                    NativeHudView(context).apply {
                        compact = true
                        this.stacked = stacked
                        update(
                            ArenaSnapshot(tanks = listOf(ArenaTank(id = 1), ArenaTank(id = 2))),
                            1,
                            2,
                            infinity = true,
                            paused = false,
                            online = false,
                        )
                    }
                layout(status, context.dp(390), context.dp(200))
                val bitmap =
                    Bitmap.createBitmap(status.width, status.height, Bitmap.Config.ARGB_8888)
                try {
                    status.draw(Canvas(bitmap))
                    val border = 0xff34434a.toInt()
                    assertEquals(border, bitmap.getPixel(status.width / 2, 0))
                    assertEquals(border, bitmap.getPixel(status.width / 2, status.height - 1))
                } finally {
                    bitmap.recycle()
                }
            }
        }
    }

    @Test
    fun headerSoundIconStaysCenteredWhenMuted() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            val header = NativeGameHeader(context, {}, {}, {})
            for (muted in listOf(false, true)) {
                header.display(false, 390f, muted, false)
                layout(header, context.dp(390), context.dp(54))
                val button =
                    (0 until header.childCount)
                        .map(header::getChildAt)
                        .filterIsInstance<ImageButton>()
                        .single {
                            it.contentDescription == if (muted) "Unmute sound" else "Mute sound"
                        }
                val glyph = RectF(button.drawable.bounds)
                button.imageMatrix.mapRect(glyph)
                glyph.offset(button.paddingLeft.toFloat(), button.paddingTop.toFloat())
                assertEquals(button.width / 2f, glyph.centerX(), .5f)
                assertEquals(button.height / 2f, glyph.centerY(), .5f)
                assertEquals(if (muted) "Unmute sound" else "Mute sound", button.contentDescription)
            }
        }
    }

    @Test
    fun switchPaintsSolidCyanOnlyWhenEnabledAndOn() {
        instrumentation.runOnMainSync {
            val context = instrumentation.targetContext
            val toggle = NativeStyle.toggle(context)
            layout(toggle, context.dp(44), context.dp(44))
            val bitmap = Bitmap.createBitmap(toggle.width, toggle.height, Bitmap.Config.ARGB_8888)
            val pixels = IntArray(bitmap.width * bitmap.height)
            fun hasCyan(): Boolean {
                bitmap.eraseColor(NativeStyle.page)
                toggle.jumpDrawablesToCurrentState()
                toggle.draw(Canvas(bitmap))
                bitmap.getPixels(pixels, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height)
                return 0xff00c8ff.toInt() in pixels
            }
            try {
                assertFalse(hasCyan())
                toggle.performClick()
                assertTrue(toggle.isChecked)
                assertTrue(hasCyan())
                toggle.isEnabled = false
                assertFalse(hasCyan())
            } finally {
                bitmap.recycle()
            }
        }
    }

    private fun layout(view: View, width: Int, height: Int) {
        view.measure(
            View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(height, View.MeasureSpec.EXACTLY),
        )
        view.layout(0, 0, width, height)
    }
}
