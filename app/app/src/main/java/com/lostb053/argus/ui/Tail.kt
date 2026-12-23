package com.lostb053.argus.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.animateOffsetAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.Eye
import com.lostb053.argus.net.Level
import kotlinx.coroutines.delay
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.sin
import kotlin.random.Random

/** Where the feathers of the tail are. The agent's window has the same (Tail.cs). */
internal object Plumage {
    private const val SPAN = 172f

    private class Ring(val radius: Float, val feathers: Int, val scale: Float)

    // Nine in the innermost, a hundred in all, in units of the icon.
    private val rings = listOf(Ring(102f, 9, 0.60f), Ring(152f, 14, 0.61f), Ring(202f, 20, 0.62f), Ring(252f, 26, 0.63f), Ring(302f, 31, 0.64f))

    data class Place(val radius: Float, val angle: Float, val scale: Float) {
        /** Its eye, seen from where all feathers start. The tail is folded at 0 and open at 1. */
        fun at(open: Float = 1f): Offset {
            val a = Math.toRadians((angle * open).toDouble())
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
    private val places = Plumage.places(eyes.size)
    val taken = Plumage.taken(places, eyes.size)
    val free = places - taken.toSet()
    private val reach = places.last().radius
    val across = 2 * (reach * 0.955f + 22)
    val high = reach * 1.02f + 54

    /** Where all feathers start. */
    val root = Offset(across / 2, reach * 1.02f + 20)

    /** The eye at [p] on a tail [width] wide, no further than [within] away. */
    fun near(p: Offset, width: Int, within: Float): Eye? {
        val unit = width / across
        val i = taken.indices.minByOrNull { ((taken[it].at() + root) * unit - p).getDistance() } ?: return null
        return eyes[i].takeIf { ((taken[i].at() + root) * unit - p).getDistance() <= within }
    }

    fun placeOf(key: String?): Plumage.Place? = eyes.indexOfFirst { it.key == key }.takeIf { it >= 0 }?.let { taken[it] }
}

internal fun colorOf(l: Level): Color = when (l) {
    Level.OK -> Online
    Level.WARN -> Tok.Warning
    Level.CRIT, Level.DOWN -> Offline
    Level.UNKNOWN -> Unknown
}

// The launcher icon's shapes, in its own coordinates.
private val Feather by lazy { PathParser().parsePathString("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z").toPath() }
private val Inner by lazy { PathParser().parsePathString("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z").toPath() }
private val Lid by lazy { PathParser().parsePathString("M48,59C50,64 58,64 60,59").toPath() }
private val Heart = Offset(54f, 56f)
private val EaseOut = CubicBezierEasing(0.16f, 1f, 0.3f, 1f)

/**
 * The hundred eyes of Argus: a feather for each of [eyes] in the colour of how it is, and grey ones for what may still
 * come. Touch or slide over it to pick one, touch it again to [onOpen] it. While [asleep] all of them are shut.
 */
@Composable
internal fun Tail(eyes: List<Eye>, picked: String?, asleep: Boolean, onPick: (Eye?) -> Unit, onOpen: (Eye) -> Unit, modifier: Modifier = Modifier) {
    val fan = remember(eyes) { Fan(eyes) }
    val worst = eyes.map { it.level }.filter { it.bad }.maxOrNull() ?: Level.OK

    // Unfolds once, not every time it scrolls into view.
    var unfolded by rememberSaveable { mutableStateOf(false) }
    val open = remember { Animatable(if (unfolded) 1f else 0f) }
    LaunchedEffect(Unit) { unfolded = true; open.animateTo(1f, tween(900, easing = EaseOut)) }
    val awake by animateFloatAsState(if (asleep) 0f else 1f, tween(900), label = "awake")
    val look by animateOffsetAsState(fan.placeOf(picked)?.at()?.let { it / it.getDistance() * 3.2f } ?: Offset.Zero, label = "look")
    val lid = remember { Animatable(1f) }
    LaunchedEffect(asleep) {
        while (!asleep) {
            delay(4_000 + Random.nextLong(6_000))
            lid.animateTo(0.05f, tween(80)); lid.animateTo(1f, tween(90))
        }
    }

    val pick by rememberUpdatedState(onPick)
    val tap by rememberUpdatedState { e: Eye? -> if (e != null && e.key == picked) onOpen(e) else onPick(e) }
    val bad = eyes.count { it.level.bad }
    val summary = "${eyes.size} things watched, " + when { asleep -> "none can be seen"; bad == 0 -> "all fine"; else -> "$bad in trouble" }
    Canvas(
        modifier.aspectRatio(fan.across / fan.high).semantics { contentDescription = summary }
            .pointerInput(fan) { detectTapGestures { tap(fan.near(it, size.width, 32.dp.toPx())) } }
            .pointerInput(fan) {
                detectHorizontalDragGestures(onDragStart = { pick(fan.near(it, size.width, 60.dp.toPx())) }) { change, _ ->
                    change.consume()
                    fan.near(change.position, size.width, 60.dp.toPx())?.let(pick)
                }
            },
    ) {
        val unit = size.width / fan.across
        withTransform({ scale(unit, unit, Offset.Zero); translate(fan.root.x, fan.root.y) }) {
            fan.free.forEach { emptyFeather(it, open.value) }
            val lit = fan.eyes.zip(fan.taken)
            lit.forEach { (e, p) -> stem(p, e.level, open.value, awake) }
            // From the outside in, so the inner ones lie on top, and the picked one above all.
            lit.sortedByDescending { it.second.radius }.forEach { (e, p) -> if (e.key != picked) feather(p, e.level, open.value, awakeAt(p, awake), false) }
            lit.firstOrNull { it.first.key == picked }?.let { (e, p) -> feather(p, e.level, open.value, awakeAt(p, awake), true) }
            bigEye(lerp(Unknown, colorOf(worst), awake), if (worst == Level.OK) awake else 0f, look, lid.value * awake)
        }
    }
}

/** The inner feathers wake first. */
private fun awakeAt(p: Plumage.Place, awake: Float): Float = ((awake * 1.8f) - (p.radius - 102f) / 200f * 0.8f).coerceIn(0f, 1f)

private inline fun DrawScope.on(p: Plumage.Place, open: Float, scale: Float, crossinline draw: DrawScope.() -> Unit) {
    val at = p.at(open)
    withTransform({
        translate(at.x, at.y)
        rotate(p.angle * open, Offset.Zero)
        scale(scale, scale, Offset.Zero)
        translate(-Heart.x, -Heart.y)
    }) { draw() }
}

private fun DrawScope.emptyFeather(p: Plumage.Place, open: Float) = on(p, open, p.scale) {
    drawPath(Feather, Tok.Surface3)
    drawPath(Inner, Tok.Surface1)
}

private fun DrawScope.stem(p: Plumage.Place, l: Level, open: Float, awake: Float) =
    drawLine(lerp(Unknown, colorOf(l), awake).copy(alpha = if (l.bad) 0.18f + 0.32f * awake else 0.18f), Offset.Zero, p.at(open) * 0.96f, 1.6f)

private fun DrawScope.feather(p: Plumage.Place, l: Level, open: Float, awake: Float, picked: Boolean) {
    val color = lerp(Unknown, colorOf(l), awake)
    on(p, open, p.scale * (if (picked) 1.55f else if (l.bad) 1f + 0.2f * awake else 1f)) {
        if (picked || l.bad) drawPath(Feather, color.copy(alpha = 0.35f), style = Stroke(7f)) // not by colour alone
        plume(color, if (l == Level.OK) awake else 0f)
        if (l == Level.UNKNOWN || awake < 0.5f) drawPath(Lid, Tok.InkSubtle, style = Stroke(2.4f, cap = StrokeCap.Round)) // shut
        else iris(color, if (l == Level.OK) awake else 0f, Offset.Zero, 1f)
    }
}

/** The feather itself. A fine one ends in sky blue ([sky] is 1), any other in a lighter shade of its colour. */
private fun DrawScope.plume(color: Color, sky: Float) {
    drawPath(Feather, Brush.verticalGradient(listOf(tip(color, sky), color), 26f, 76f))
    drawPath(Inner, lerp(color, Tok.Canvas, 0.78f))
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
