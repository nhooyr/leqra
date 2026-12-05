package com.leqra.android

import android.content.Context
import android.content.res.Configuration
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import com.leqra.android.NativeStyle.add
import com.leqra.android.NativeStyle.dp
import com.leqra.core.ArenaSnapshot
import com.leqra.core.RoomRules
import java.util.Locale
import kotlin.math.ceil

internal data class RoundAnnouncement(
    val heading: String,
    val title: String,
    val detail: String,
    val winnerPaint: String? = null,
    val result: Boolean = false,
    val bold: Boolean = true,
    val countdown: Boolean = false,
)

internal class RoundAnnouncementSequence {
    private var previousPhase = ""
    private var weaponsLiveUntil = 0L

    fun update(
        snapshot: ArenaSnapshot?,
        rules: RoomRules,
        primaryID: Int,
        secondaryID: Int?,
        finishingProjectile: Boolean,
        nowMillis: Long,
    ): RoundAnnouncement? {
        val phase = snapshot?.phase.orEmpty()
        if (phase != "playing") weaponsLiveUntil = 0L
        else if (previousPhase == "countdown") weaponsLiveUntil = nowMillis + 800
        previousPhase = phase
        return when {
            snapshot == null -> null
            phase == "countdown" -> {
                val stage = if (rules.mode == "survival") "WAVE" else "ROUND"
                val round = String.format(Locale.ROOT, "%02d", snapshot.round)
                RoundAnnouncement(
                    "$stage $round",
                    ceil(snapshot.phaseTime).toInt().coerceAtLeast(1).toString(),
                    "Bounce. Dodge. Outlast.",
                    countdown = true,
                )
            }
            phase == "playing" && nowMillis < weaponsLiveUntil ->
                RoundAnnouncement("WEAPONS LIVE", "GO", "")
            phase == "roundOver" && !finishingProjectile -> {
                val winner =
                    winnerPresentation(snapshot, rules, primaryID, secondaryID, member = null)
                val detail = "NEW MAZE IN ${ceil(snapshot.phaseTime).toInt().coerceAtLeast(0)}"
                if (snapshot.winner < 0) RoundAnnouncement("", "ROUND DRAW", detail, result = true)
                else
                    RoundAnnouncement(
                        "",
                        "${winner.label} WINS",
                        detail,
                        winner.color,
                        result = true,
                        bold = winner.bold,
                    )
            }
            else -> null
        }
    }
}

/** Readable, wrapping announcements centered in the playable portion of the arena. */
internal class NativeRoundAnnouncement(context: Context) : FrameLayout(context) {
    private val sequence = RoundAnnouncementSequence()
    private val card = NativeStyle.column(context, 10).apply { gravity = Gravity.CENTER }
    private val heading = NativeStyle.label(context, "", 12f, NativeStyle.soft, mono = true)
    private val title =
        NativeStyle.label(context, "", 72f, NativeStyle.accent, true).apply {
            gravity = Gravity.CENTER
        }
    private val detail =
        NativeStyle.label(context, "", 12f, NativeStyle.soft).apply { gravity = Gravity.CENTER }
    private val headingBadge = countdownBadge()
    private val detailBadge = countdownBadge()
    private val resultBackground =
        NativeStyle.background(context, 0xf2192127.toInt(), 6, 0xff34434a.toInt())
    private var current: RoundAnnouncement? = null
    var compact = false
        set(value) {
            if (field == value) return
            field = value
            current?.let {
                updateBadgePadding(it.countdown)
                updateTitleSize(it, resources.configuration)
            }
        }

    init {
        addView(card, LayoutParams(-2, -2, Gravity.CENTER))
        card.add(heading, width = -2, gap = 5)
        card.add(title, width = -2, gap = 5)
        card.add(detail, width = -2, gap = 0)
        visibility = View.GONE
        isClickable = false
        isFocusable = false
    }

    fun update(session: GameSession, snapshot: ArenaSnapshot) {
        val active = session.screen == Screen.PLAYING && !session.infinity
        val shown =
            sequence.update(
                snapshot.takeIf { active },
                session.rules,
                session.localID,
                session.localID2,
                active && session.finishingProjectilePresentation,
                android.os.SystemClock.uptimeMillis(),
            )
        if (shown == current) return
        if (shown != null && shown.countdown != current?.countdown) {
            val countdown = shown.countdown
            heading.background = if (countdown) headingBadge else null
            detail.background = if (countdown) detailBadge else null
            val color = if (countdown) NativeStyle.text else NativeStyle.soft
            heading.setTextColor(color)
            detail.setTextColor(color)
            updateBadgePadding(countdown)
        }
        current = shown
        visibility = if (shown == null) View.GONE else View.VISIBLE
        if (shown == null) return
        heading.text = shown.heading
        heading.visibility = if (shown.heading.isEmpty()) View.GONE else View.VISIBLE
        title.text = shown.title
        updateTitleSize(shown, resources.configuration)
        title.setTypeface(
            title.typeface,
            if (shown.bold) android.graphics.Typeface.BOLD else android.graphics.Typeface.NORMAL,
        )
        title.setTextColor(shown.winnerPaint?.let(NativeStyle::mappedPaint) ?: NativeStyle.accent)
        detail.text = shown.detail
        detail.visibility = if (shown.detail.isEmpty()) View.GONE else View.VISIBLE
        card.background = if (shown.result) resultBackground else null
    }

    fun setSafeArea(left: Int, right: Int, bottom: Int) {
        setPadding(left + context.dp(12), 0, right + context.dp(12), bottom)
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        current?.let { updateTitleSize(it, newConfig) }
    }

    private fun countdownBadge() =
        NativeStyle.background(context, 0xe8111a1f.toInt(), 4, 0x26ffffff)

    private fun updateBadgePadding(countdown: Boolean) {
        val headingHorizontal = context.dp(if (countdown) 14 else 0)
        val headingVertical = context.dp(if (!countdown) 0 else if (compact) 3 else 9)
        heading.setPadding(headingHorizontal, headingVertical, headingHorizontal, headingVertical)
        val detailHorizontal = context.dp(if (countdown) 11 else 0)
        val detailVertical = context.dp(if (!countdown) 0 else if (compact) 3 else 7)
        detail.setPadding(detailHorizontal, detailVertical, detailHorizontal, detailVertical)
        val cardVertical = context.dp(if (countdown && compact) 4 else 10)
        card.setPadding(context.dp(10), cardVertical, context.dp(10), cardVertical)
    }

    private fun updateTitleSize(shown: RoundAnnouncement, config: Configuration) {
        title.textSize =
            if (shown.result) 28f
            else if (compact) 32f
            else if (config.orientation == Configuration.ORIENTATION_LANDSCAPE) 64f else 96f
    }
}
