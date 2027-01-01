package com.lostb053.argus.ui.common

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.ui.overview.colorOf
import com.lostb053.argus.ui.services.where
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlin.math.PI
import kotlin.math.ceil
import kotlin.math.exp
import kotlin.math.roundToInt
import kotlin.math.sin

/** How a heart beats: not at all, weakly and then stronger while something is being started, or well. */
internal enum class Beat { NONE, WAKING, WELL }

/**
 * How something is, on the screen of a heart monitor as wide as there is room: a flat line while it is down, beats
 * that grow while it is being started, and strong green ones once it is well. The agent's window has the same (Pulse.cs).
 */
@Composable
internal fun Pulse(level: Level, beat: Beat, modifier: Modifier = Modifier) {
    val heart = remember { Beating(level, beat) }
    LaunchedEffect(Unit) { heart.run() }
    LaunchedEffect(level, beat) { heart.show(level, beat) }
    Canvas(modifier.height(28.dp)) { draw(heart) }
}

/** The points of one beat. */
private const val POINTS = 84

/** The trace of a beat, up to 1: a small dip, the spike, a deeper dip, and a low wave. */
private val Trace = FloatArray(POINTS) { i ->
    val t = i.toFloat() / POINTS
    when {
        t < 0.34f || t >= 0.86f -> 0f
        t < 0.40f -> -0.16f * (t - 0.34f) / 0.06f
        t < 0.47f -> -0.16f + 1.16f * (t - 0.40f) / 0.07f
        t < 0.55f -> 1 - 1.42f * (t - 0.47f) / 0.08f
        t < 0.60f -> -0.42f * (0.60f - t) / 0.05f
        t < 0.66f -> 0f
        else -> 0.22f * sin(PI.toFloat() * (t - 0.66f) / 0.20f)
    }
}

/** What moves in a [Pulse]. Frames are drawn only while something does. */
private class Beating(private var level: Level, private var beat: Beat) {
    /** Read when drawing: another number is another picture. */
    private var frame by mutableIntStateOf(0)
    private val wake = Channel<Unit>(Channel.CONFLATED)

    /** The line as it was drawn last, from one end to the other. */
    var line = FloatArray(1)
        private set
    private var from = wanted
    private var mix = 1f

    /** Where the dot is, from one end to the other. */
    var at = 1f
        private set

    /** How much the line fades before the dot. */
    var moving = 0f
        private set
    private var strength = strongest

    /** How much is still to be drawn once the heart stops. */
    private var left = 0f

    val color: Color get() = lerp(from, wanted, mix)
    private val wanted: Color get() = if (beat == Beat.WELL) Online else colorOf(level)
    private val strongest: Float get() = when (beat) {
        Beat.NONE -> 0f
        Beat.WAKING -> 0.75f
        Beat.WELL -> 1f
    }

    fun show(level: Level, beat: Beat) {
        if (level == this.level && beat == this.beat) return
        from = color
        mix = 0f
        this.level = level
        this.beat = beat
        left = 1f
        wake.trySend(Unit)
    }

    /** Makes room for so many [beats]. */
    fun fit(beats: Int) {
        if (line.size != beats * POINTS + 1) line = FloatArray(beats * POINTS + 1, ::now)
    }

    private fun now(point: Int): Float = strength * Trace[point % POINTS]

    /** Moves everything on for as long as it is shown. */
    suspend fun run() {
        val still = currentCoroutineContext()[MotionDurationScale]?.scaleFactor == 0f
        if (beat == Beat.NONE) wake.receive()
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

    /** All of it as it is, without anything that moves. */
    private fun rest() {
        mix = 1f
        at = 1f
        moving = 0f
        left = 0f
        strength = strongest
        line = FloatArray(line.size, ::now)
    }

    /** Returns whether there is more to move: as long as the heart beats, and until the rest of the line is flat. */
    private fun step(seconds: Float): Boolean {
        val beats = beat != Beat.NONE
        val draws = beats || left > 0
        mix = minOf(1f, mix + 4 * seconds)
        strength += (strongest - strength) * (1 - exp(-seconds * if (beat == Beat.WAKING) 0.55f else 6f))
        moving += ((if (draws) 1f else 0f) - moving) * (1 - exp(-7 * seconds))
        if (draws) draw(seconds / (SECONDS_A_BEAT * (line.size / POINTS)), beats)
        return beats || left > 0 || mix < 1 || moving > 0.02f
    }

    /** Draws another [share] of the line, and starts anew at its end. */
    private fun draw(share: Float, beats: Boolean) {
        fun ink(points: IntRange) = points.forEach { line[it] = if (beats) now(it) else 0f }
        val end = line.lastIndex
        val before = ceil(at * end).toInt()
        at += share
        if (!beats) left -= share
        ink(before..minOf(end, (at * end).toInt()))
        if (at < 1) return
        at = if (beats || left > 0) at - 1 else 1f
        if (at < 1) ink(0..(at * end).toInt())
    }

    /** Makes whoever draws notice the next frame. */
    fun watch(): Int = frame

    private companion object {
        const val SECONDS_A_BEAT = 0.7f
    }
}

private fun DrawScope.draw(h: Beating) {
    h.watch()
    val edge = 5.dp.toPx() // so that nothing is cut off at the ends
    val wide = size.width - 2 * edge
    h.fit((wide / 44.dp.toPx()).roundToInt().coerceIn(2, 24))
    val end = h.line.lastIndex
    fun on(point: Int) = Offset(edge + wide * point / end, size.height * 0.57f - h.line[point] * 12.dp.toPx())
    val path = Path().apply {
        moveTo(on(0).x, on(0).y)
        for (i in 1..end) on(i).let { lineTo(it.x, it.y) }
    }
    // The longer ago it was drawn, the fainter it is, and right before the dot there is nothing.
    val head = h.at.coerceIn(0f, 1f)
    fun stop(where: Float, age: Float) = minOf(1f, where) to h.color.copy(alpha = 1 - h.moving * minOf(1f, age * 1.15f))
    val ink =
        Brush.horizontalGradient(
            stop(0f, head),
            stop(head, 0f),
            stop(head + 0.001f, 1f),
            stop(head + 0.13f, 0.87f),
            stop(1f, head),
            startX = edge,
            endX = size.width - edge,
        )
    drawPath(path, ink, style = Stroke(1.8.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
    val dot = on((head * end).roundToInt())
    drawCircle(h.color.copy(alpha = 0.28f), 4.6.dp.toPx(), dot)
    drawCircle(lerp(h.color, Color.White, 0.35f * h.moving), 2.1.dp.toPx(), dot)
}
