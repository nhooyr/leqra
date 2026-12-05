package com.leqra.android

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.drawable.Drawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.RippleDrawable
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.HorizontalScrollView
import android.widget.ImageButton
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import com.leqra.android.NativeStyle.add
import com.leqra.android.NativeStyle.background
import com.leqra.android.NativeStyle.button
import com.leqra.android.NativeStyle.column
import com.leqra.android.NativeStyle.dp
import com.leqra.android.NativeStyle.label
import com.leqra.android.NativeStyle.row
import kotlin.math.ceil

/** Shared gameplay header, including the static screenshot presentation. */
internal class NativeGameHeader(
    context: Context,
    openVersion: () -> Unit,
    toggleSound: () -> Unit,
    openMenu: () -> Unit,
    toggleFullscreen: () -> Unit = {},
    openRoom: () -> Unit = {},
    openSidebar: (() -> Unit)? = null,
) : LinearLayout(context) {
    private val brand = row(context)
    private val brandMark = NativeStyle.brandIcon(context)
    private val brandSubtitle = label(context, "TANK ARENA", 12f, NativeStyle.muted, mono = true)
    private val roomButton =
        button(context, "ROOM", openRoom, role = "share").apply {
            minimumWidth = 0
            minWidth = 0
            setPadding(context.dp(6), 0, context.dp(6), 0)
            visibility = GONE
        }
    private val soundButton = iconButton(toggleSound)
    private val fullscreenButton = iconButton(toggleFullscreen)
    private val hasSidebar = openSidebar != null
    private val sidebarButton = iconButton {
        openSidebar?.invoke()
    }
        .apply {
            displayIcon(context.getDrawable(R.drawable.ic_sidebar), "Open sidebar")
            visibility = if (hasSidebar) VISIBLE else GONE
        }
    private val menuButton = iconButton(openMenu)
    private val spacer = View(context)
    private val versionMark = context.getDrawable(R.drawable.ic_github)
    private val statusScroll =
        HorizontalScrollView(context).apply {
            isHorizontalScrollBarEnabled = false
            isFillViewport = true
        }
    private var status: NativeStatusView? = null
    private lateinit var versionBadge: TextView
    private var combinedStatus = false
    private var soundMuted: Boolean? = null
    private var fullscreenActive: Boolean? = null
    private var inGame: Boolean? = null

    init {
        orientation = HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        setPadding(context.dp(12), context.dp(5), context.dp(8), context.dp(5))
        brand.add(brandMark, 36, 36, gap = 0)
        val names = column(context)
        names.add(
            label(context, "leqra", 17f, NativeStyle.text, true).apply {
                contentDescription = "leqra"
            },
            gap = 3,
        )
        names.add(brandSubtitle, gap = 0)
        brand.add(names, width = -2, gap = 0)
        add(brand, width = -2, gap = 0)
        add(
            label(context, BuildConfig.VERSION_NAME, 12f, NativeStyle.muted, mono = true).apply {
                versionBadge = this
                contentDescription = "View leqra on GitHub"
                tooltipText = "leqra ${BuildConfig.VERSION_NAME}"
                gravity = Gravity.CENTER_VERTICAL
                foregroundGravity = Gravity.CENTER
                setSingleLine()
                minHeight = context.dp(32)
                minimumWidth = context.dp(32)
                setPaddingRelative(context.dp(5), 0, context.dp(5), 0)
                compoundDrawablePadding = context.dp(4)
                setCompoundDrawablesRelativeWithIntrinsicBounds(versionMark, null, null, null)
                background = background(context, NativeStyle.surface, 8, 0xff34434a.toInt())
                isClickable = true
                isFocusable = true
                setOnClickListener { openVersion() }
            },
            width = -2,
            gap = 0,
        )
        addView(spacer, LayoutParams(0, 0, 1f))
        add(roomButton, -2, 36, gap = 0)
        add(soundButton, 44, 44, gap = 0)
        add(fullscreenButton, 44, 44, gap = 0)
        add(sidebarButton, 44, 44, gap = 0)
        add(menuButton, 44, 44, gap = 0)
    }

    fun placeStatus(status: NativeStatusView, combined: Boolean) {
        this.status = status
        combinedStatus = combined
        if (!combined) status.configureInline(false, false)
        status.setBackgroundColor(
            if (combined) android.graphics.Color.TRANSPARENT else NativeStyle.surface,
        )
        if (combined && status.parent !== statusScroll) {
            (status.parent as? ViewGroup)?.removeView(status)
            statusScroll.addView(status, ViewGroup.LayoutParams(-2, -2))
            addView(statusScroll, indexOfChild(spacer), LayoutParams(0, -2, 1f))
        } else if (!combined && status.parent === statusScroll) {
            statusScroll.removeView(status)
            removeView(statusScroll)
            (parent as? LinearLayout)?.let {
                it.addView(status, it.indexOfChild(this) + 1, LayoutParams(-1, -2))
            }
        }
        statusScroll.visibility = status.visibility
        spacer.visibility = if (combined && status.visibility == VISIBLE) GONE else VISIBLE
    }

    fun display(
        landscape: Boolean,
        widthDp: Float,
        muted: Boolean,
        playing: Boolean,
        fullscreen: Boolean = false,
        roomCode: String? = null,
        showSidebar: Boolean = true,
    ) {
        val sidebarVisible = hasSidebar && showSidebar
        val compact =
            combinedStatus && widthDp < 960 ||
                widthDp < (if (sidebarVisible) 390 else 375) ||
                (roomCode != null && widthDp < 500)
        val compactTablet = combinedStatus && widthDp < 960
        status?.configureInline(combinedStatus, compactTablet)
        if (combinedStatus)
            status?.leaderboardButton?.let {
                if (it.parent !== this) {
                    (it.parent as? ViewGroup)?.removeView(it)
                    addView(it, indexOfChild(roomButton))
                }
                (it.layoutParams as LayoutParams).marginEnd = context.dp(4)
            }
        brandSubtitle.visibility = if (combinedStatus || landscape || compact) GONE else VISIBLE
        brandMark.visibility = if (compact && !combinedStatus) GONE else VISIBLE
        val markSize = context.dp(if (combinedStatus) 28 else 36)
        if (brandMark.layoutParams.width != markSize) {
            brandMark.layoutParams =
                (brandMark.layoutParams as LayoutParams).apply {
                    width = markSize
                    height = markSize
                }
        }
        sidebarButton.visibility = if (sidebarVisible) VISIBLE else GONE
        val brandGap = context.dp(if (compact) 4 else 8)
        if (brand.paddingEnd != brandGap) brand.setPaddingRelative(0, 0, brandGap, 0)
        roomButton.visibility = if (roomCode == null) GONE else VISIBLE
        if (roomCode != null) roomButton.contentDescription = "Room $roomCode"
        updateVersionBadge(compactTablet || (!combinedStatus && !versionFits(widthDp)))
        if (soundMuted != muted) {
            soundMuted = muted
            soundButton.displayIcon(
                if (muted) "muted" else "sound",
                if (muted) "Unmute sound" else "Mute sound",
                !muted,
            )
        }
        if (fullscreenActive != fullscreen) {
            fullscreenActive = fullscreen
            fullscreenButton.displayIcon(
                "fullscreen",
                if (fullscreen) "Exit fullscreen" else "Enter fullscreen",
                fullscreen,
            )
        }
        if (inGame != playing) {
            inGame = playing
            menuButton.displayIcon(
                if (playing) "pause" else "controls",
                if (playing) "Pause game" else "Controls",
            )
        }
    }

    private fun versionFits(widthDp: Float): Boolean {
        val visibleWidth =
            listOf(brand, roomButton, soundButton, fullscreenButton, sidebarButton, menuButton)
                .filter { it.visibility == VISIBLE }
                .sumOf {
                    val explicitWidth = it.layoutParams.width
                    if (explicitWidth > 0) explicitWidth
                    else {
                        it.measure(0, 0)
                        it.measuredWidth
                    }
                }
        val versionWidth =
            ceil(versionBadge.paint.measureText(BuildConfig.VERSION_NAME)).toInt() +
                versionBadge.paddingLeft +
                versionBadge.paddingRight +
                (versionMark?.intrinsicWidth ?: 0) +
                versionBadge.compoundDrawablePadding
        return paddingLeft + visibleWidth + versionWidth + paddingRight <=
            widthDp * resources.displayMetrics.density
    }

    private fun updateVersionBadge(iconOnly: Boolean) {
        val version = if (iconOnly) "" else BuildConfig.VERSION_NAME
        if (versionBadge.text.toString() == version) return
        versionBadge.text = version
        versionBadge.setCompoundDrawablesRelativeWithIntrinsicBounds(
            if (iconOnly) null else versionMark,
            null,
            null,
            null,
        )
        versionBadge.foreground = if (iconOnly) context.getDrawable(R.drawable.ic_github) else null
        versionBadge.contentDescription =
            if (iconOnly) "View leqra ${BuildConfig.VERSION_NAME} on GitHub"
            else "View leqra on GitHub"
    }

    private fun iconButton(action: () -> Unit) =
        ImageButton(context).apply {
            scaleType = ImageView.ScaleType.CENTER
            stateListAnimator = null
            setOnClickListener { action() }
        }

    private fun ImageButton.displayIcon(
        kind: String,
        description: String,
        active: Boolean = false,
    ) = displayIcon(NativeStyle.icon(context, kind, active), description, active)

    private fun ImageButton.displayIcon(
        icon: Drawable?,
        description: String,
        active: Boolean = false,
    ) {
        setImageDrawable(icon)
        contentDescription = description
        background =
            InsetDrawable(
                RippleDrawable(
                    ColorStateList.valueOf(0x3340d5ff),
                    background(
                        context,
                        NativeStyle.surface,
                        8,
                        if (active) 0x6640d5ff else NativeStyle.edge,
                    ),
                    null,
                ),
                context.dp(4),
            )
        setPadding(0, 0, 0, 0)
    }
}
