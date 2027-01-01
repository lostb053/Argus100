package com.lostb053.argus.ui.overview

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Happening
import com.lostb053.argus.net.agent.Rewind
import com.lostb053.argus.ui.common.Look
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.common.Unknown
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt

/** The most events on the card; all of them are one tap away. */
private const val LATEST = 6

/** What happened on each day, such as "Today", the latest first. */
internal fun byDay(events: List<Happening>, now: Long, zone: ZoneId): List<Pair<String, List<Happening>>> {
    val today = Instant.ofEpochSecond(now).atZone(zone).toLocalDate()
    return events.asReversed().groupBy { Instant.ofEpochSecond(it.at).atZone(zone).toLocalDate() }.map { (day, those) -> dayText(day, today) to those }
}

/** What to say about [past] when nothing happened. */
internal fun quiet(past: Rewind): String {
    val days = ((past.to - past.from).toDouble() / Rewind.DAY).roundToInt()
    return "Nothing happened in the last " + if (days == 1) "day" else "$days days"
}

/**
 * The latest of what happened in the time that [look] is about, so that nobody has to slide over the wave to find out.
 * Picking something looks back at it, after [onGo] made sure that this can be seen.
 */
@Composable
internal fun HappeningsCard(look: LookBack, past: Rewind, onGo: () -> Unit) {
    var all by remember { mutableStateOf(false) }
    val zone = remember { ZoneId.systemDefault() }
    val latest = remember(past) { byDay(past.events.takeLast(LATEST), past.to, zone) }
    fun go(e: Happening) {
        all = false
        onGo()
        look.go(e.at)
    }
    Panel(Modifier.fillMaxWidth()) {
        if (latest.isEmpty()) Text(quiet(past), style = MaterialTheme.typography.labelMedium, color = Tok.InkTertiary)
        latest.forEachIndexed { i, (day, those) ->
            DayTitle(day, Modifier.padding(top = if (i > 0) 8.dp else 0.dp))
            those.forEach { HappeningRow(it, clock(zone), look, lines = 2) { go(it) } }
        }
        if (past.events.size > LATEST) {
            Text(
                "Show all ${past.events.size}",
                style = MaterialTheme.typography.labelMedium,
                color = Tok.Sky,
                modifier = Modifier.padding(top = 4.dp).clip(RoundedCornerShape(6.dp)).clickable(role = Role.Button) { all = true }.padding(
                    horizontal = 2.dp,
                    vertical = 8.dp,
                ),
            )
        }
    }
    if (all) HappeningsSheet(look, past, zone, onDismiss = { all = false }, onGo = ::go)
}

/** Everything that happened, day by day. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun HappeningsSheet(look: LookBack, past: Rewind, zone: ZoneId, onDismiss: () -> Unit, onGo: (Happening) -> Unit) {
    val everything = remember(past) { byDay(past.events, past.to, zone) }
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Surface1) {
        LazyColumn(Modifier.padding(horizontal = 16.dp).navigationBarsPadding()) {
            item { Text("What happened", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() }) }
            everything.forEach { (day, those) ->
                item { DayTitle(day, Modifier.padding(top = 14.dp)) }
                items(those) { HappeningRow(it, clock(zone), look, lines = 2) { onGo(it) } }
            }
            item { Spacer(Modifier.size(24.dp)) }
        }
    }
}

@Composable
private fun DayTitle(day: String, modifier: Modifier) = Text(
    day,
    style = MaterialTheme.typography.labelMedium,
    color = Tok.InkSubtle,
    modifier = modifier.padding(horizontal = 2.dp, vertical = 3.dp).semantics { heading() },
)

/** The time of day is enough below the name of the day. */
private fun clock(zone: ZoneId): DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm", Locale.ENGLISH).withZone(zone)

/** Something that happened. It is lit while [look] is at it, and dimmed while that is at a time before it. */
@Composable
internal fun HappeningRow(e: Happening, time: DateTimeFormatter, look: LookBack, lines: Int, onClick: () -> Unit) {
    val later = look.at?.let { e.at > it } == true
    Row(
        Modifier.fillMaxWidth().alpha(if (later) 0.45f else 1f).clip(RoundedCornerShape(6.dp)).background(
            if (e in look.news) Tok.Surface3 else Color.Transparent,
        )
            .clickable(onClickLabel = "Look back at it", onClick = onClick).padding(horizontal = 2.dp, vertical = 5.dp),
    ) {
        Box(Modifier.padding(top = 5.dp).size(6.dp).background(colorOf(e), CircleShape))
        Spacer(Modifier.width(9.dp))
        Text(
            time.format(Instant.ofEpochSecond(e.at)),
            style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
            color = Tok.InkSubtle,
            modifier = Modifier.padding(top = 1.dp),
        )
        Spacer(Modifier.width(9.dp))
        Text(
            buildAnnotatedString {
                append(e.title)
                withStyle(SpanStyle(color = Tok.InkSubtle)) { append("  ${e.says}") }
            },
            style = MaterialTheme.typography.labelMedium,
            maxLines = lines,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

private fun colorOf(e: Happening): Color = when (e.kind) {
    Happening.WORSE, Happening.BETTER -> colorOf(e.level)
    Happening.FIXED -> Online
    Happening.UNFIXED -> Offline
    "restart", "update" -> Tok.Sky
    else -> Unknown
}
