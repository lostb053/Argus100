package com.lostb053.argus.ui.overview

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.common.Unknown
import com.lostb053.argus.ui.services.where
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.sin
import kotlin.math.sqrt
import kotlin.random.Random

/** Where the feathers of the tail are. The agent's window has the same (FeatherView.cs). */
internal object Plumage {
    private const val SPAN = 172f

    private data class Ring(val radius: Float, val feathers: Int, val scale: Float)

    // Nine in the innermost, a hundred in all, in units of the icon.
    private val rings = listOf(Ring(102f, 9, 0.60f), Ring(152f, 14, 0.61f), Ring(202f, 20, 0.62f), Ring(252f, 26, 0.63f), Ring(302f, 31, 0.64f))

    data class Place(val radius: Float, val angle: Float, val scale: Float) {
        /** Its ring, from 0 on. */
        val ring: Float get() = (radius - 102) / 50

        /** Its eye, seen from where all feathers start. [turned] is another angle, as while the tail opens or sways. */
        fun at(turned: Float = angle): Offset {
            val a = Math.toRadians(turned.toDouble())
            val (sin, cos) = sin(a).toFloat() to cos(a).toFloat()
            return Offset(sin * radius * (1 - 0.045f * abs(sin)), -cos * radius * 1.02f)
        }
    }

    /** A hundred places from the inside out, and another ring whenever that is not enough. */
    fun places(needed: Int): List<Place> {
        val all = mutableListOf<Place>()
        var ring = 0
        while (ring < rings.size || all.size < needed) {
            val extra = maxOf(0, ring - rings.lastIndex)
            val r = rings[ring - extra]
            val feathers = r.feathers + 5 * extra
            repeat(feathers) { i -> all += Place(r.radius + 50 * extra, SPAN * ((i + 0.5f) / feathers - 0.5f), r.scale) }
            ring++
        }
        return all
    }

    /** The places of the first so many feathers, from left to right: whole rings, and the middle of the last one. */
    fun taken(places: List<Place>, count: Int): List<Place> =
        places.groupBy { it.radius }.values.flatMap { ring -> ring.sortedBy { abs(it.angle) } }.take(count)
            .sortedWith(compareBy({ it.angle }, { it.radius }))
}

/** [Plumage] for so many things, with the size it needs. */
private class Fan(watched: List<Eye>) {
    /** In the order they lie, from left to right. */
    val eyes = watched.sortedBy { it.side }
    val keys = eyes.map { it.key }
    private val places = Plumage.places(eyes.size)
    val taken = Plumage.taken(places, eyes.size)
    val free = places - taken.toSet()
    val reach = places.last().radius
    val across = 2 * (reach * 0.955f + 22)
    val high = reach * 1.02f + 54

    /** Where all feathers start. */
    val root = Offset(across / 2, reach * 1.02f + 20)

    /** The eye at [p] on a tail [width] wide, no further than [within] away. */
    fun near(p: Offset, width: Int, within: Float): Eye? {
        val unit = width / across
        fun far(i: Int) = ((taken[i].at() + root) * unit - p).getDistance()
        return taken.indices.filter { eyes[it].level != Level.NONE }.minByOrNull(::far)?.takeIf { far(it) <= within }?.let { eyes[it] }
    }
}

internal fun colorOf(l: Level): Color = when (l) {
    Level.OK -> Online
    Level.WARN -> Tok.Warning
    Level.CRIT, Level.DOWN -> Offline
    Level.UNKNOWN, Level.NONE -> Unknown
}

// The launcher icon's shapes, in its own coordinates.
private val Shape by lazy { PathParser().parsePathString("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z").toPath() }
private val Inner by lazy { PathParser().parsePathString("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z").toPath() }
private val Lid by lazy { PathParser().parsePathString("M48,59C50,64 58,64 60,59").toPath() }
private val Heart = Offset(54f, 56f)

/**
 * The hundred eyes of Argus: a feather for each of [eyes] in the colour of how it is, and grey ones for what may still
 * come. They open like a peacock's tail, blink now and then, look at the finger, and flare when something happens.
 *
 * Touch or slide over it to pick one, touch it again to [onOpen] it. While [asleep] all of them are shut.
 * [past] is where a look back is, from 0 to 1 along the time below the tail: they watch it, and sway as it moves.
 * They also watch the feather of what is [waking], because it is being started again.
 */
@Composable
internal fun FeatherView(
    eyes: List<Eye>,
    picked: String?,
    asleep: Boolean,
    onPick: (Eye?) -> Unit,
    onOpen: (Eye) -> Unit,
    modifier: Modifier = Modifier,
    waking: String? = null,
    past: () -> Float? = { null },
) {
    val fan = remember(eyes) { Fan(eyes) }
    // Unfolds once, not every time it scrolls into view.
    var unfolded by rememberSaveable { mutableStateOf(false) }
    val tail = remember { Moving(fan, unfolded, asleep) }
    LaunchedEffect(Unit) {
        unfolded = true
        tail.run()
    }
    // Without a frame to draw nobody is looking.
    LaunchedEffect(Unit) {
        while (true) {
            delay(9_000 + Random.nextLong(9_000))
            withFrameNanos { tail.blink() }
        }
    }
    LaunchedEffect(fan, asleep) { tail.show(fan, asleep, news = past() == null) }
    LaunchedEffect(picked, fan.keys) { tail.pick(picked) }
    LaunchedEffect(waking, fan.keys) { tail.wake(waking) }
    LaunchedEffect(past) { snapshotFlow(past).collect(tail::lookBack) }

    val pick by rememberUpdatedState(onPick)
    val tap by rememberUpdatedState { e: Eye? -> if (e != null && e.key == picked) onOpen(e) else onPick(e) }
    val watched = eyes.count { it.level != Level.NONE }
    val bad = eyes.count { it.level.bad }
    val summary = "$watched things watched, " + when {
        asleep -> "none can be seen"
        bad == 0 -> "all fine"
        else -> "$bad in trouble"
    }
    Box(modifier.aspectRatio(fan.across / fan.high).semantics { contentDescription = summary }) {
        // The free places never move, so they are recorded once.
        Canvas(Modifier.matchParentSize().graphicsLayer()) { inFan(fan) { fan.free.forEach { emptyFeather(it, it.angle, 1f) } } }
        Canvas(
            Modifier.matchParentSize().graphicsLayer()
                .pointerInput(fan.keys) { detectTapGestures { tap(tail.fan.near(it, size.width, 32.dp.toPx())) } }
                .pointerInput(fan.keys) {
                    fun at(p: Offset) = p * (tail.fan.across / size.width) - tail.fan.root
                    detectHorizontalDragGestures(
                        onDragStart = {
                            tail.lookAt(at(it))
                            pick(tail.fan.near(it, size.width, 60.dp.toPx()))
                        },
                        onDragEnd = { tail.lookAt(null) },
                        onDragCancel = { tail.lookAt(null) },
                    ) { change, _ ->
                        change.consume()
                        tail.lookAt(at(change.position))
                        tail.fan.near(change.position, size.width, 60.dp.toPx())?.let(pick)
                    }
                },
        ) { inFan(tail.fan) { draw(tail) } }
    }
}

private inline fun DrawScope.inFan(fan: Fan, crossinline draw: DrawScope.() -> Unit) {
    val unit = size.width / fan.across
    withTransform({
        scale(unit, unit, Offset.Zero)
        translate(fan.root.x, fan.root.y)
    }) { draw() }
}

/** One feather, and what is going on with it. */
private class Feather(val place: Plumage.Place, eye: Eye) {
    var eye = eye
        private set
    private var before = eye.level

    /** From how it was before to how it is. */
    private var mix = 1f

    /** For how many seconds it has drawn attention, or less than none. */
    var flare = -1f
        private set

    /** How much it does. */
    var much = 1f
        private set

    // What was not always watched keeps its colour while it comes or goes.
    private val from: Level get() = if (before == Level.NONE) eye.level else before
    val to: Level get() = if (eye.level == Level.NONE) before else eye.level

    val color: Color get() = lerp(colorOf(from), colorOf(to), mix)
    val sky: Float get() = between(sky(from), sky(to))
    val size: Float get() = between(size(from), size(to))

    /** Whether there is a feather at all, from 0 to 1. */
    val there: Float get() = between(if (before == Level.NONE) 0f else 1f, if (eye.level == Level.NONE) 0f else 1f)

    private fun between(a: Float, b: Float) = a + (b - a) * mix

    /** Shows how it is now. With [news], getting worse or better draws attention. */
    fun show(now: Eye, news: Boolean) {
        if (now.level != eye.level) {
            before = eye.level
            mix = 0f
            if (news && (now.level.bad || eye.level.bad)) flare()
        }
        eye = now
    }

    fun flare(much: Float = 1f) {
        flare = 0f
        this.much = much
    }

    /** Returns whether there is more to move. */
    fun step(seconds: Float): Boolean {
        mix = minOf(1f, mix + seconds / TURNING)
        if (flare >= 0) flare = (flare + seconds).let { if (it > FLARING) -1f else it }
        return mix < 1f || flare >= 0
    }

    companion object {
        private const val TURNING = 0.28f
        const val FLARING = 1.1f
    }
}

private fun size(l: Level) = if (l.bad) 1.2f else 1f

/** What is fine ends in sky blue. */
private fun sky(l: Level) = if (l == Level.OK) 1f else 0f

/** Everything that moves in the tail, in the units of the icon. Frames are drawn only while something does. */
private class Moving(fan: Fan, unfolded: Boolean, private var asleep: Boolean) {
    /** Read when drawing: another number is another picture. */
    private var frame by mutableIntStateOf(0)
    private val wake = Channel<Unit>(Channel.CONFLATED)

    var fan = fan
        private set
    var feathers = feathersOf(fan)
        private set
    var picked: Feather? = null
        private set
    private var waking: Feather? = null
    private var opened = if (unfolded) FOREVER else 0f
    private var wave = FOREVER
    private var lid = FOREVER

    /** How far the outermost feathers have swayed, in degrees, and how fast. */
    private var lean = 0f
    private var leaning = 0f

    /** From shut to open, for the big eye and, a little later, for each ring. */
    private var awake = if (asleep) 0f else 1f
    private var target: Offset? = null
    private var gazeAt = Offset.Zero
    private var gaze = 0f
    private var past: Float? = null

    /** The big eye's colour, and how it was before. */
    private var worst = worst()
    private var worstBefore = worst
    private var worstMix = 1f

    private fun feathersOf(f: Fan) = f.eyes.zip(f.taken) { e, p -> Feather(p, e) }

    private fun worst() =
        feathers.map { it.eye.level }.filter { it.bad }.maxOrNull() ?: if (feathers.any { it.eye.level == Level.OK }) Level.OK else Level.UNKNOWN

    /** Shows how things are now. With [news], what got worse or better draws attention. */
    fun show(now: Fan, asleep: Boolean, news: Boolean) {
        if (now.keys != fan.keys) {
            feathers = feathersOf(now).also {
                picked = null
                waking = null
            }
        } else {
            feathers.forEachIndexed { i, f -> f.show(now.eyes[i], news && !asleep && !this.asleep) }
        }
        fan = now
        this.asleep = asleep
        worst().let {
            if (it != worst) {
                worstBefore = worst
                worst = it
                worstMix = 0f
            }
        }
        stir()
    }

    fun pick(key: String?) {
        picked = feathers.firstOrNull { it.eye.key == key }?.also { it.flare() }
        stir()
    }

    /** All eyes look at this one until it is up, and it stirs. */
    fun wake(key: String?) {
        waking = feathers.firstOrNull { it.eye.key == key }
        stir()
    }

    /** The point that all eyes look at, seen from where the feathers start, or null for straight ahead. */
    fun lookAt(p: Offset?) {
        target = p
        stir()
    }

    /** The knob of the time below is at [share]. Time that rushes past makes the feathers sway. */
    fun lookBack(share: Float?) {
        val before = past
        past = share
        if (share != null && before != null) leaning = (leaning + (before - share) * 260).coerceIn(-70f, 70f)
        lookAt(share?.let { Offset((it - 0.5f) * fan.across, 150f) })
    }

    fun blink() {
        if (!asleep) {
            wave = 0f
            lid = 0f
            stir()
        }
    }

    private fun stir() {
        wake.trySend(Unit)
    }

    /** Moves everything on for as long as the tail is shown. */
    suspend fun run() {
        // Without animations everything is where it belongs at once.
        val still = currentCoroutineContext()[MotionDurationScale]?.scaleFactor == 0f
        while (true) {
            var last = withFrameNanos { it }
            do {
                val more = withFrameNanos { now ->
                    val seconds = if (still) 60f else ((now - last) / 1e9f).coerceIn(0f, 0.05f)
                    last = now
                    if (still) {
                        lean = 0f
                        leaning = 0f
                        waking = null
                    }
                    step(seconds).also { frame++ }
                }
            } while (more)
            wake.receive()
        }
    }

    /** Returns whether there is more to move. */
    private fun step(seconds: Float): Boolean {
        opened = minOf(FOREVER, opened + seconds)
        wave = minOf(FOREVER, wave + seconds)
        lid = minOf(FOREVER, lid + seconds)
        awake = if (asleep) maxOf(0f, awake - seconds / WAKING) else minOf(1f, awake + seconds / WAKING)
        worstMix = minOf(1f, worstMix + seconds / 0.4f)
        waking?.let { if (it.flare < 0) it.flare(STIRRING) }
        // Each of these has to happen, whatever the others say.
        val moves = swing(seconds) or gaze(seconds) or feathers.fold(false) { more, f -> f.step(seconds) or more }
        return moves || opened < OPENING + LATER * 6 + RATTLING || wave < WAVING + BLINKING || lid < BLINKING || awake != (if (asleep) 0f else 1f) ||
            worstMix < 1f
    }

    /** A spring: the tail swings back after every push. */
    private fun swing(seconds: Float): Boolean {
        leaning += (-70 * lean - 7.5f * leaning) * seconds
        lean += leaning * seconds
        val swings = abs(lean) > 0.02f || abs(leaning) > 0.2f
        if (!swings) {
            lean = 0f
            leaning = 0f
        }
        return swings
    }

    /** The eyes turn to what there is to see, or straight ahead again. */
    private fun gaze(seconds: Float): Boolean {
        val to = target ?: (waking ?: picked)?.place?.at()
        if (to == null) {
            gaze -= gaze * minOf(1f, seconds * 5)
            if (gaze < 0.02f) gaze = 0f
            return gaze > 0
        }
        gazeAt = if (gaze < 0.05f) to else gazeAt + (to - gazeAt) * minOf(1f, seconds * 14)
        gaze += (1 - gaze) * minOf(1f, seconds * 8)
        return gaze < 0.99f || (to - gazeAt).getDistance() > 0.5f
    }

    /** Where a feather is right now: the tail opens from the inside out, shakes a little, and sways. */
    fun angle(p: Plumage.Place): Float {
        var angle = p.angle
        val end = OPENING + LATER * 6
        if (opened < end + RATTLING) {
            val t = ((opened - LATER * p.ring) / OPENING).coerceIn(0f, 1f) - 1
            angle *= 1 + 2.2f * t * t * t + 1.2f * t * t // a little too far, and back
            val rest = opened - end
            if (rest > 0) angle += 0.9f * sin(rest * 70 + p.radius) * exp(-7 * rest) * (p.radius / 302)
        }
        return angle + lean * p.radius / 302
    }

    /** The inner feathers wake first. */
    fun awake(p: Plumage.Place): Float = (awake * 1.8f - p.ring / 4 * 0.8f).coerceIn(0f, 1f)

    /** How far an eye is open while a wave of blinking runs through the tail from left to right. */
    fun open(p: Plumage.Place): Float = shut((wave - (p.angle / 172 + 0.5f) * WAVING) / BLINKING)

    private fun shut(t: Float) = if (t > 0 && t < 1) abs(cos(t * PI.toFloat())) else 1f

    /** How far the pupil at [at] is off its middle, on a feather turned by [angle], and at most [most]. */
    fun look(at: Offset, angle: Float, most: Float): Offset {
        val to = gazeAt - at
        val far = to.getDistance()
        if (gaze <= 0 || far < 1) return Offset.Zero
        val much = most * gaze * minOf(1f, far / 60) / far
        val a = Math.toRadians(-angle.toDouble())
        val (sin, cos) = sin(a).toFloat() to cos(a).toFloat()
        return Offset((to.x * cos - to.y * sin) * much, (to.x * sin + to.y * cos) * much)
    }

    fun drawBigEye(scope: DrawScope) = with(scope) {
        val color = lerp(Unknown, lerp(colorOf(worstBefore), colorOf(worst), worstMix), awake)
        bigEye(color, (sky(worstBefore) + (sky(worst) - sky(worstBefore)) * worstMix) * awake, look(Offset.Zero, 0f, 3.2f), shut(lid / BLINKING) * awake)
    }

    /** Makes whoever draws notice the next frame. */
    fun watch(): Int = frame

    companion object {
        private const val FOREVER = 1e6f

        // In seconds: of each ring, between two of them, and the shaking at the end.
        private const val OPENING = 0.75f
        private const val LATER = 0.07f
        private const val RATTLING = 0.6f
        private const val WAKING = 0.9f

        /** How much a feather flares while it is being started. */
        private const val STIRRING = 0.4f
        private const val WAVING = 1f
        private const val BLINKING = 0.17f
    }
}

private fun DrawScope.draw(tail: Moving) {
    tail.watch()
    tail.feathers.forEach { f -> if (f.eye.level != Level.NONE) stem(f, tail) }
    // First what is well, so that trouble is never covered, and the picked one above all. The outer ones lie behind the inner ones.
    val (bad, well) = tail.feathers.filter { it !== tail.picked }.partition { it.eye.level.bad }
    (well.sortedByDescending { it.place.radius } + bad.sortedByDescending { it.place.radius }).forEach { feather(it, tail, false) }
    tail.picked?.let { feather(it, tail, true) }
    tail.drawBigEye(this)
}

private fun DrawScope.stem(f: Feather, tail: Moving) {
    val awake = tail.awake(f.place)
    val color = lerp(Unknown, f.color, awake)
    drawLine(color.copy(alpha = if (f.eye.level.bad) 0.18f + 0.32f * awake else 0.18f), Offset.Zero, f.place.at(tail.angle(f.place)) * 0.96f, 1.6f)
}

private inline fun DrawScope.on(p: Plumage.Place, angle: Float, scale: Float, crossinline draw: DrawScope.() -> Unit) {
    val at = p.at(angle)
    withTransform({
        translate(at.x, at.y)
        rotate(angle, Offset.Zero)
        scale(scale, scale, Offset.Zero)
        translate(-Heart.x, -Heart.y)
    }) { draw() }
}

private fun DrawScope.emptyFeather(p: Plumage.Place, angle: Float, alpha: Float) = on(p, angle, p.scale) {
    drawPath(Shape, Tok.Surface3, alpha)
    drawPath(Inner, Tok.Surface1, alpha)
}

private fun DrawScope.feather(f: Feather, tail: Moving, picked: Boolean) {
    val angle = tail.angle(f.place)
    val there = f.there
    if (there < 1) emptyFeather(f.place, angle, 1 - there)
    if (there <= 0) return
    val awake = tail.awake(f.place)
    val color = lerp(Unknown, f.color, awake)
    val sky = f.sky * awake
    var scale = f.place.scale * if (picked) 1.55f else 1 + (f.size - 1) * awake
    if (f.flare >= 0) {
        scale *= 1 + 1.1f * f.much * exp(-4.5f * f.flare) * sin(9 * f.flare)
        val t = f.flare / Feather.FLARING
        drawCircle(color.copy(alpha = 0.7f * (1 - t)), 12 + 46 * sqrt(t), f.place.at(angle), style = Stroke(3 * (1 - t) + 0.5f))
    }
    on(f.place, angle, scale) {
        if (picked || f.to.bad) drawPath(Shape, color.copy(alpha = 0.35f * there), style = Stroke(7f)) // not by colour alone
        plume(color, sky, there)
        if (f.to == Level.UNKNOWN || awake < 0.5f) {
            drawPath(Lid, Tok.InkSubtle, there, Stroke(2.4f, cap = StrokeCap.Round)) // shut
        } else {
            iris(color, sky, tail.look(f.place.at(angle), angle, 2.8f), tail.open(f.place))
        }
    }
}

/** The feather itself. A fine one ends in sky blue ([sky] is 1), any other in a lighter shade of its colour. */
private fun DrawScope.plume(color: Color, sky: Float, alpha: Float = 1f) {
    drawPath(Shape, Brush.verticalGradient(listOf(tip(color, sky), color), 26f, 76f), alpha)
    drawPath(Inner, lerp(color, Tok.Canvas, 0.78f), alpha)
}

private fun tip(color: Color, sky: Float): Color = lerp(lerp(color, Color.White, 0.25f), Tok.Sky, sky)

private fun DrawScope.iris(color: Color, sky: Float, look: Offset, lid: Float) {
    fun disc(c: Color, at: Offset, rx: Float, ry: Float) = drawOval(c, Offset(at.x - rx, at.y - ry), Size(rx * 2, ry * 2))
    val at = Offset(54f, 60f) + look
    disc(tip(color, sky), at, 7f, maxOf(0.6f, 8.5f * lid))
    disc(Tok.Canvas, at + look * 0.35f + Offset(0f, 1f), 3.6f, maxOf(0.3f, 4.4f * lid))
    if (lid > 0.6f) disc(Tok.Ink, at + look * 0.35f + Offset(2f, -3f), 1.6f, 1.6f)
}

/** The eye all feathers start from. Its colour is how the worst of them is. */
private fun DrawScope.bigEye(color: Color, sky: Float, look: Offset, lid: Float) = withTransform({
    scale(2f, 2f, Offset.Zero)
    translate(-Heart.x, -Heart.y - 8f)
}) {
    drawCircle(Brush.radialGradient(listOf(color.copy(alpha = 0.27f), color.copy(alpha = 0f)), Offset(54f, 54f), 28f), 28f, Offset(54f, 54f))
    plume(color, sky)
    if (lid <= 0f) drawPath(Lid, Tok.InkSubtle, style = Stroke(2f, cap = StrokeCap.Round)) else iris(color, sky, look, lid)
}
