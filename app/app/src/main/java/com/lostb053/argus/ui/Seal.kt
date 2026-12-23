package com.lostb053.argus.ui

import androidx.compose.foundation.Canvas
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.PathParser
import com.lostb053.argus.net.Check
import com.lostb053.argus.net.Eye
import com.lostb053.argus.net.Level
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.sin
import java.time.Instant

// In units of the picture, which is SIDE wide and high. The agent's window has the same one (Seal.cs).
private const val SIDE = 60f
private const val RADIUS = 21f
private val Center = Offset(SIDE / 2, SIDE / 2)
private val Hinge = Offset(25f, 28.5f)
private val Shackle by lazy { PathParser().parsePathString("M25,28.5V24.5A5,5 0 0 1 35,24.5V28.5").toPath() }
private val Box by lazy { PathParser().parsePathString("M22.5,27.5V37A2,2 0 0 0 24.5,39H35.5A2,2 0 0 0 37.5,37V27.5Z").toPath() }
private val Line = Stroke(2f, cap = StrokeCap.Round, join = StrokeJoin.Round)

/**
 * A [check] as a small picture. A login is a padlock that springs open once nobody has to log in any more. A backup is
 * a box in a ring that fills up until the next one is due, and each new one drops in. With [knock] it first knocks at
 * the door, or looks around for a file.
 */
@Composable
internal fun Seal(check: Check, modifier: Modifier = Modifier, knock: Boolean = false) {
    // It moves into place once, not every time it scrolls into view.
    var seen by rememberSaveable { mutableStateOf(false) }
    val seal = remember { Sealing(check, seen, knock) }
    LaunchedEffect(Unit) { seen = true; seal.run() }
    LaunchedEffect(check) { seal.show(check) }
    Canvas(modifier) {
        val unit = size.minDimension / SIDE
        withTransform({
            translate((size.width - SIDE * unit) / 2, (size.height - SIDE * unit) / 2)
            scale(unit, unit, Offset.Zero)
        }) { draw(seal) }
    }
}

/** Everything that moves in a [Seal]. Frames are drawn only while something does. */
private class Sealing(private var check: Check, seen: Boolean, knock: Boolean) {
    /** Read when drawing: another number is another picture. */
    private var frame by mutableIntStateOf(0)
    private val wake = Channel<Unit>(Channel.CONFLATED)
    val backup = check.kind == Eye.BACKUP

    /** For how many seconds it has knocked. */
    var knocked = if (knock) -LATER else KNOCKING
        private set
    private var level = if (knock) Level.UNKNOWN else check.level
    private var before = level

    /** From how it was before to how it is. */
    private var mix = 1f
    private var wanted = share()

    /** How much of the ring is there. */
    var ring = if (seen) wanted else 0f
        private set

    /** How far the lock is open, a little more while it springs, and how fast that changes. */
    var open = if (knock || seen && !loose) 0f else 1f
        private set
    private var speed = 0f

    /** How far the newest file has fallen, from 0 to 1. */
    var fallen = 1f
        private set

    val color: Color get() = lerp(colorOf(before), colorOf(level), mix)
    private val loose: Boolean get() = !backup && check.level == Level.CRIT

    private fun share() = if (backup) check.over(Instant.now()) else 1f

    fun show(now: Check) {
        if (now.newestAt != null && now.newestAt != check.newestAt) fallen = 0f
        check = now
        wanted = share()
        wake.trySend(Unit)
    }

    /** Moves everything on for as long as it is shown. */
    suspend fun run() {
        val still = currentCoroutineContext()[MotionDurationScale]?.scaleFactor == 0f
        while (true) {
            var last = withFrameNanos { it }
            do {
                val more = withFrameNanos { now ->
                    val seconds = ((now - last) / 1e9f).coerceIn(0f, 0.05f)
                    last = now
                    frame++
                    (!still && step(seconds)).also { moves -> if (!moves) rest() }
                }
            } while (more)
            wake.receive()
        }
    }

    /** Everything is where it belongs. */
    private fun rest() {
        level = check.level
        before = level
        knocked = KNOCKING
        ring = wanted
        open = if (loose) 1f else 0f
        speed = 0f
        fallen = 1f
    }

    /** Returns whether there is more to move. */
    private fun step(seconds: Float): Boolean {
        val hidden = knocked < FOUND
        knocked = minOf(KNOCKING, knocked + seconds)
        if (knocked < FOUND) return true
        if (hidden && backup && check.newestAt != null) fallen = 0f
        if (check.level != level) { before = level; level = check.level; mix = 0f }
        mix = minOf(1f, mix + 3 * seconds)
        ring += (wanted - ring) * (1 - exp(-6 * seconds))
        fallen = minOf(1f, fallen + seconds / FALLING)
        return spring(seconds) || knocked < KNOCKING || mix < 1f || fallen < 1f || abs(wanted - ring) > 0.002f
    }

    private fun spring(seconds: Float): Boolean {
        val to = if (loose) 1f else 0f
        speed += ((to - open) * 260 - speed * 15) * seconds
        open += speed * seconds
        return abs(to - open) + abs(speed) > 0.01f
    }

    /** Makes whoever draws notice the next frame. */
    fun watch(): Int = frame

    companion object {
        // In seconds: two knocks, when it shows what it found, how long it waits before them, and the fall of a file.
        const val KNOCKING = 1.15f
        private const val FOUND = 0.65f
        private const val LATER = 0.3f
        private const val FALLING = 0.8f
    }
}

private fun DrawScope.draw(s: Sealing) {
    s.watch()
    val color = s.color
    drawCircle(Brush.radialGradient(listOf(color.copy(alpha = 0.16f), color.copy(alpha = 0f)), Center, SIDE / 2), SIDE / 2, Center)
    drawCircle(Tok.Surface3, RADIUS, Center, style = Stroke(3f))
    // Next to the shackle, the ring gives way with it.
    val gap = if (s.backup) 0f else 80 * s.open.coerceIn(0f, 1f)
    arc(color, gap, 360 * s.ring - gap)
    if (s.backup && s.ring > 0.02f && s.ring < 0.99f) drawCircle(Tok.Ink, 1.9f, onRing(360 * s.ring))
    val inside = lerp(color, Tok.Canvas, 0.8f)
    if (s.backup) {
        if (s.knocked > 0 && s.knocked < Sealing.KNOCKING) light(s.knocked / Sealing.KNOCKING)
        box(color, inside, s.fallen)
    } else {
        ripples(color, s.knocked)
        lock(color, inside, s.open)
    }
}

/** Clockwise from the top, in degrees. */
private fun onRing(degrees: Float): Offset {
    val a = degrees * PI.toFloat() / 180
    return Center + Offset(sin(a), -cos(a)) * RADIUS
}

private fun DrawScope.arc(color: Color, start: Float, sweep: Float) {
    if (sweep >= 1) drawArc(color, start - 90, sweep, false, Center - Offset(RADIUS, RADIUS), Size(2 * RADIUS, 2 * RADIUS), style = Stroke(3f, cap = StrokeCap.Round))
}

/** Runs around the ring once, in search of a file. */
private fun DrawScope.light(share: Float) = arc(Color.White.copy(alpha = 0.75f * sin(PI.toFloat() * share)), 360 * share - 30, 60f)

/** Two knocks at the door. */
private fun DrawScope.ripples(color: Color, knocked: Float) = listOf(0f, 0.2f).forEach { at ->
    val age = (knocked - at) / 0.6f
    if (age > 0 && age < 1) drawCircle(color.copy(alpha = 0.55f * (1 - age)), RADIUS + 9 - 7 * (1 - age) * (1 - age), Center, style = Stroke(1.5f))
}

private fun DrawScope.lock(color: Color, inside: Color, open: Float) {
    withTransform({
        translate(0f, -1.5f * open)
        rotate(-34 * open, Hinge)
    }) { drawPath(Shackle, color, style = Line) }
    val (at, size) = Offset(21.5f, 28.5f) to Size(17f, 12f)
    drawRoundRect(inside, at, size, CornerRadius(3f))
    drawRoundRect(color, at, size, CornerRadius(3f), Line)
    drawCircle(color, 1.8f, Offset(30f, 34.5f))
}

private fun DrawScope.box(color: Color, inside: Color, fallen: Float) {
    drawPath(Box, inside)
    drawPath(Box, color, style = Line)
    drawLine(color, Offset(27.5f, 32f), Offset(32.5f, 32f), 2f, StrokeCap.Round)
    if (fallen > 0 && fallen < 0.75f) {
        val down = fallen / 0.75f
        drawRoundRect(Color.White.copy(alpha = minOf(1f, fallen * 6, (0.75f - fallen) * 8)), Offset(27f, 22 * down * down), Size(6f, 7.5f), CornerRadius(1.2f))
    }
    val lid = Offset(20.5f, 21.5f - if (fallen < 1) 3.5f * sin(PI.toFloat() * minOf(1f, fallen * 1.15f)) else 0f)
    drawRoundRect(inside, lid, Size(19f, 6f), CornerRadius(1.8f))
    drawRoundRect(color, lid, Size(19f, 6f), CornerRadius(1.8f), Line)
}
