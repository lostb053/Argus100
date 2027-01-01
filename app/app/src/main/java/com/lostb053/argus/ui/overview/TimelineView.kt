package com.lostb053.argus.ui.overview

import android.view.HapticFeedbackConstants
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Happening
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Rewind
import com.lostb053.argus.net.agent.Step
import com.lostb053.argus.ui.common.Look
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.services.every
import com.lostb053.argus.ui.services.where
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.pow

/** Where in the time that passed the overview is, and how it gets there. */
@Stable
internal class LookBack(private val scope: CoroutineScope) {
    /** What it looks at. It stays the same until it is back to now. */
    var past by mutableStateOf<Rewind?>(null)
        private set

    /** Where the knob is, from 0 to 1. */
    var knob by mutableFloatStateOf(1f)
        private set

    /** The time that is looked at (Unix seconds), or null for now. */
    var at by mutableStateOf<Long?>(null)
        private set
    var playing by mutableStateOf(false)
        private set

    /** What happened at the time where the knob arrived, until it moves on. */
    var news by mutableStateOf(emptyList<Happening>())
        private set

    /** Nobody was looking then. */
    val blind: Boolean get() = at?.let { past?.knows(it) } == false

    private var way: Job? = null

    /** Everything [live] as it was then, or null for now. */
    fun eyes(live: List<Eye>): List<Eye>? = at?.let { past?.at(it, live) }

    /** What just happened to [eye], if anything did. */
    fun saidOf(eye: Eye): String? = news.firstOrNull { it.key == eye.key }?.says

    /** Shows another time, from now on. A look back at the same days goes on. */
    fun show(now: Rewind?) {
        val same = abs((now?.length ?: 0) - (past?.length ?: 0)) < 600
        if (same && at != null) return
        past = now
        if (!same) {
            stop()
            put(1f)
        }
    }

    fun put(share: Float) {
        val r = past
        knob = share.coerceIn(0f, 1f)
        val t = if (r == null || knob >= 0.9985f) null else r.from + Math.round(knob.toDouble() * r.length)
        if (t != at) {
            at = t
            news = emptyList()
        }
    }

    /** Follows the finger. Close to something that happened, it goes exactly there. */
    fun drag(share: Float, near: Float) {
        val r = past ?: return
        stop()
        val e = r.events.minByOrNull { abs(r.share(it.at) - share) }?.takeIf { abs(r.share(it.at) - share) < near }
        if (e == null) {
            put(share)
        } else if (at != e.at) {
            arrive(e.at)
        }
    }

    /** Goes to [t], or back to now. */
    fun go(t: Long?) = move {
        val to = t?.let { past?.share(it) } ?: 1f
        glide(to, (abs(to - knob) * 1200).toInt().coerceIn(250, 700))
        if (t != null) arrive(t)
    }

    /** Goes through everything that happened, from where it is or else from the start, and rests at each. */
    fun play() = move {
        val r = past ?: return@move
        playing = true
        if (at == null) glide(0f, 600)
        while (true) {
            val now = at ?: break
            val next = r.moments.firstOrNull { it[0].at > now }?.get(0)?.at
            glide(next?.let(r::share) ?: 1f, (((next?.let(r::share) ?: 1f) - knob) * 9000).toInt().coerceIn(300, 4000))
            arrive(next ?: break)
            delay((24_000L / r.moments.size).coerceIn(600, 1500))
        }
    }

    fun stop() {
        way?.cancel()
        playing = false
    }

    private fun move(way: suspend () -> Unit) {
        stop()
        this.way = scope.launch {
            way()
            playing = false
        }
    }

    private suspend fun glide(to: Float, millis: Int) =
        animate(knob, to, animationSpec = tween(millis, easing = if (millis > 1000) LinearEasing else FastOutSlowInEasing)) { share, _ -> put(share) }

    private fun arrive(t: Long) {
        val r = past ?: return
        put(r.share(t))
        at = t // the knob is not that exact
        news = r.moments.firstOrNull { it[0].at <= t && t <= it.last().at }.orEmpty()
    }
}

private val Rewind.length: Long get() = to - from

/** Whole hours, days or weeks to write below the wave, whatever leaves room to read them. */
internal fun marks(r: Rewind, zone: ZoneId): List<Pair<Long, String>> {
    val days = (r.to - r.from) / 86_400.0
    val from = Instant.ofEpochSecond(r.from).atZone(zone)
    val (count, unit, format) = when {
        days <= 1.1 -> Triple(6L, ChronoUnit.HOURS, "HH:mm")
        days <= 7.1 -> Triple(1L, ChronoUnit.DAYS, "EEE")
        else -> Triple(7L, ChronoUnit.DAYS, "d MMM")
    }
    val write = DateTimeFormatter.ofPattern(format, Locale.ENGLISH)
    return generateSequence(from.truncatedTo(ChronoUnit.DAYS)) {
        it.plus(count, unit)
    }.dropWhile { it <= from }.takeWhile { it.toEpochSecond() < r.to }.map { it.toEpochSecond() to write.format(it) }.toList()
}

/** Such as "Yesterday", "Saturday" or "3 December". */
internal fun dayText(day: LocalDate, today: LocalDate): String = when (val days = ChronoUnit.DAYS.between(day, today)) {
    0L -> "Today"
    1L -> "Yesterday"
    else -> DateTimeFormatter.ofPattern(if (days < 7) "EEEE" else "d MMMM", Locale.ENGLISH).format(day)
}

/** Such as "Yesterday at 03:14" and "10h 5m ago". */
internal fun whenText(at: Long, now: Long, zone: ZoneId): Pair<String, String> {
    val (then, today) = Instant.ofEpochSecond(at).atZone(zone) to Instant.ofEpochSecond(now).atZone(zone)
    val day = dayText(then.toLocalDate(), today.toLocalDate())
    val ago = Duration.ofSeconds(now - at)
    val since = when {
        ago.toDays() > 0 -> "${ago.toDays()}d ${ago.toHours() % 24}h"
        ago.toHours() > 0 -> "${ago.toHours()}h ${ago.toMinutes() % 60}m"
        else -> "${ago.toMinutes()}m"
    }
    return "$day at ${DateTimeFormatter.ofPattern("HH:mm").format(then)}" to "$since ago"
}

private val High = 68.dp
private val Middle = 24.dp
private val Marks = 48.dp
private val Side = 10.dp

/**
 * The last day, week or month as a sound wave: loud where the machines were busy, amber and red where something was
 * wrong, with a dot for every update and restart. Slide over it to look back. [level] is how it was at that time.
 */
@Composable
internal fun TimelineView(look: LookBack, level: Level, modifier: Modifier = Modifier) {
    val r = look.past ?: return
    val view = LocalView.current
    var held by remember { mutableStateOf(false) }
    val swell by animateFloatAsState(if (held || look.playing) 1f else 0f, label = "swell")
    val grown = remember(r.to - r.from > 2 * Rewind.DAY, r.to - r.from > 8 * Rewind.DAY) { Animatable(0f) }
    LaunchedEffect(grown) { grown.animateTo(1f, tween(900, easing = LinearEasing)) }
    // A tick for everything that happened, as if it could be felt.
    LaunchedEffect(look.news) { if (held && look.news.isNotEmpty()) view.performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK) }
    val zone = remember { ZoneId.systemDefault() }
    val words = rememberTextMeasurer()
    val small = MaterialTheme.typography.labelSmall.copy(color = Tok.InkTertiary)
    val marks = remember(r) { marks(r, zone) }
    val told = look.at?.let { whenText(it, r.to, zone).first } ?: "now"
    Canvas(
        modifier.fillMaxWidth().height(High)
            .semantics {
                contentDescription = "Look back"
                stateDescription = told
                progressBarRangeInfo = ProgressBarRangeInfo(look.knob, 0f..1f)
                setProgress {
                    look.drag(it, 0f)
                    true
                }
            }
            .pointerInput(r) { detectTapGestures { look.drag(share(it.x, size.width, Side.toPx()), 8.dp.toPx() / size.width) } }
            .pointerInput(r) {
                detectHorizontalDragGestures(onDragStart = { held = true }, onDragEnd = { held = false }, onDragCancel = { held = false }) { change, _ ->
                    change.consume()
                    look.drag(share(change.position.x, size.width, Side.toPx()), 3.dp.toPx() / size.width)
                }
            },
    ) {
        val (wide, middle) = size.width - 2 * Side.toPx() to Middle.toPx()
        bars(r.steps, look.knob, wide, middle, grown.value, swell)
        r.events.filter { it.kind == "restart" || it.kind == "update" }.forEach {
            val share = r.share(it.at)
            drawCircle(if (share <= look.knob) Tok.Sky else Tok.HairlineStrong, 2.dp.toPx(), Offset(Side.toPx() + share * wide, Marks.toPx()))
        }
        marks.forEach { (t, text) ->
            val m = words.measure(text, small)
            val x = Side.toPx() + r.share(t) * wide - m.size.width / 2
            if (x >= 0 && x + m.size.width <= size.width) drawText(m, topLeft = Offset(x, size.height - m.size.height))
        }
        knob(Offset(Side.toPx() + look.knob * wide, middle), level, swell)
    }
}

private fun share(x: Float, width: Int, side: Float): Float = ((x - side) / (width - 2 * side)).coerceIn(0f, 1f)

private fun topOf(l: Level): Color = if (l == Level.OK) Tok.Sky else lerp(colorOf(l), Color.White, 0.25f)

private fun DrawScope.bars(steps: List<Step>, knob: Float, wide: Float, middle: Float, grown: Float, swell: Float) {
    val thick = maxOf(1.5f, wide / steps.size * 0.62f)
    val brushes = steps.map { it.level }.distinct().associateWith { Brush.verticalGradient(listOf(topOf(it), colorOf(it)), 0f, 2 * middle) }
    steps.forEachIndexed { i, s ->
        val share = (i + 0.5f) / steps.size
        var high = when {
            s.level == Level.UNKNOWN -> 2.dp
            else -> (4 + 34 * ((s.load ?: 0.0) / 100).coerceIn(0.0, 1.0).pow(0.7)).dp + if (s.level == Level.WARN) {
                5.dp
            } else if (s.level.bad) {
                9.dp
            } else {
                0.dp
            }
        }.toPx()
        val far = (share - knob) * wide / 22.dp.toPx()
        if (s.level != Level.UNKNOWN) high *= 1 + 0.45f * swell * exp(-far * far)
        // They rise from left to right.
        val left = 1 - (grown * 2 - share).coerceIn(0f, 1f)
        high = minOf(2 * middle, high * (1 - left * left * left))
        drawRoundRect(
            brushes.getValue(s.level),
            Offset(Side.toPx() + share * wide - thick / 2, middle - high / 2),
            Size(thick, high),
            CornerRadius(thick / 2),
            alpha = if (share <= knob) 1f else 0.28f,
        )
    }
}

/** An eye in the colour of that time. */
private fun DrawScope.knob(at: Offset, level: Level, swell: Float) {
    drawLine(Tok.InkMuted, Offset(at.x, 0f), Offset(at.x, Marks.toPx()), 1.dp.toPx())
    val r = (9 + 3 * swell).dp.toPx()
    drawCircle(Tok.Surface1, r + 2.dp.toPx(), at)
    drawCircle(Brush.verticalGradient(listOf(topOf(level), colorOf(level)), at.y - r, at.y + r), r, at)
    drawCircle(Tok.Surface1, r * 0.6f, at)
    drawCircle(Tok.Ink, r * 0.28f, at)
}

/** Plays it, and chooses how far back it goes. While looking back it says when that is, and gets back to now. */
@Composable
internal fun WaveControls(look: LookBack, back: Looking) {
    if (look.past == null) return
    val at = look.at
    Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier.size(36.dp).clip(CircleShape).background(Tok.Surface2).border(1.dp, Tok.HairlineStrong, CircleShape)
                .clickable(onClickLabel = if (look.playing) "Pause" else "Play it back", role = Role.Button) { if (look.playing) look.stop() else look.play() }
                .drawBehind { if (look.playing) pause() else play() },
        )
        Spacer(Modifier.width(10.dp))
        if (at == null) {
            Row(
                Modifier.clip(RoundedCornerShape(9.dp))
                    .background(Tok.Canvas)
                    .border(1.dp, Tok.Hairline, RoundedCornerShape(9.dp))
                    .padding(2.dp)
                    .selectableGroup(),
            ) {
                listOf(1 to "Day", 7 to "Week", 30 to "Month").forEach { (d, name) ->
                    val on = d == back.days
                    Box(
                        Modifier.clip(RoundedCornerShape(7.dp))
                            .background(if (on) Tok.Surface4 else Color.Transparent)
                            .selectable(on, role = Role.RadioButton) { back.onDays(d) }
                            .padding(horizontal = 12.dp, vertical = 7.dp),
                    ) {
                        Text(name, style = MaterialTheme.typography.labelMedium, color = if (on) Tok.Ink else Tok.InkSubtle, maxLines = 1)
                    }
                }
            }
        } else {
            val (day, ago) = whenText(at, System.currentTimeMillis() / 1000, ZoneId.systemDefault())
            Column(Modifier.weight(1f)) {
                Text(day, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(ago, style = MaterialTheme.typography.labelSmall, color = Tok.InkSubtle, maxLines = 1)
            }
            Box(
                Modifier.clip(RoundedCornerShape(9.dp)).background(Tok.Surface2).border(1.dp, Tok.HairlineStrong, RoundedCornerShape(9.dp)).clickable(
                    role = Role.Button,
                ) { look.go(null) }.padding(horizontal = 12.dp, vertical = 9.dp),
            ) {
                Text("Back to now", style = MaterialTheme.typography.labelMedium, color = Tok.InkMuted, maxLines = 1)
            }
        }
    }
}

private fun DrawScope.play() {
    val path =
        Path().apply {
            moveTo(size.width * 0.40f, size.height * 0.31f)
            lineTo(size.width * 0.70f, size.height / 2)
            lineTo(size.width * 0.40f, size.height * 0.69f)
            close()
        }
    drawPath(path, Tok.InkMuted, style = Stroke(1.5.dp.toPx(), join = StrokeJoin.Round))
    drawPath(path, Tok.InkMuted, style = Fill)
}

private fun DrawScope.pause() = listOf(0.36f, 0.54f).forEach { x ->
    drawRoundRect(Tok.InkMuted, Offset(size.width * x, size.height * 0.32f), Size(size.width * 0.1f, size.height * 0.36f), CornerRadius(1.5.dp.toPx()))
}

/** A look back at [past], which is replaced by a newer one while nobody looks. */
@Composable
internal fun rememberLookBack(past: Rewind?): LookBack {
    val scope = rememberCoroutineScope()
    val look = remember { LookBack(scope) }
    LaunchedEffect(past) { look.show(past) }
    return look
}
