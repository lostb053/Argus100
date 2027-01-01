package com.lostb053.argus.ui.overview

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.Happening
import com.lostb053.argus.net.agent.HostHealth
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Rewind
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/** Such as "1 service" or "3 services". */
internal fun many(n: Int, what: String): String = if (n == 1) "1 $what" else "$n ${what}s"

/** How everything is, in one line. */
internal fun headline(eyes: List<Eye>, away: Away? = null): String {
    val bad = eyes.count { it.trouble }
    return when {
        away == Away.OFFLINE -> "This phone is offline"
        away == Away.NOT_ALLOWED -> "Argus needs permission to reach your network"
        away == Away.VPN_OFF -> "Your VPN is off"
        away == Away.ELSEWHERE -> "Can't be reached from here"
        eyes.any { it.note == Eyes.CHECKING } -> "Looking around…"
        bad == 1 -> "1 thing needs your attention"
        bad > 1 -> if (bad == eyes.count { it.kind == Eye.SERVICE } &&
            eyes.none { it.level == Level.OK || it.note == Eyes.STRANGER }
        ) {
            "Nothing answers"
        } else {
            "$bad things need your attention"
        }
        eyes.any { it.level == Level.WARN } -> "Worth a look"
        else -> "All is well"
    }
}

/** The same about a time that has passed. Unless it is [known], nobody was looking. */
internal fun story(eyes: List<Eye>, known: Boolean): String {
    val bad = eyes.filter { it.trouble }
    return when {
        !known -> "Argus was asleep"
        bad.size == 1 -> "${bad[0].name} ${was(bad[0].note)}"
        bad.size > 1 -> "${bad.size} things needed attention"
        eyes.any { it.level == Level.WARN } -> "Worth a look"
        else -> "All was well"
    }
}

/** What is noted about something, such as "is unhealthy", without its name before it. */
internal fun noted(note: String): String = note.removePrefix("is ").removePrefix("has ").replaceFirstChar { it.uppercase() }

/** The same in the past and in a few words, to go after its name. */
internal fun was(note: String): String {
    val short = note.substringBefore(':').substringBefore(',')
    return when (short.substringBefore(' ')) {
        "is" -> "was" + short.removePrefix("is")
        "can't" -> "couldn't" + short.removePrefix("can't")
        "has" -> "had" + short.removePrefix("has")
        "had", "did" -> short
        "will" -> "was filling up"
        "memory" -> "was short of memory"
        else -> "was $short"
    }
}

/** What that is based on, or what would help. */
internal fun subline(eyes: List<Eye>, away: Away? = null): String = when (away) {
    Away.OFFLINE -> "Nothing can be checked until it has a connection."
    Away.NOT_ALLOWED -> "Android only lets it reach your services once you allow it to find devices nearby."
    Away.VPN_OFF -> "Nothing at home can be seen without it."
    Away.ELSEWHERE -> "Your services can't be reached from this network."
    null -> counted(eyes)
}

/** What there is, such as "2 machines · 16 of 17 services up". */
private fun counted(eyes: List<Eye>): String {
    val (all, others) = eyes.filter { it.level != Level.NONE }.partition { it.kind == Eye.SERVICE }
    val (hidden, services) = all.partition { it.note == Eyes.HIDDEN }
    val machines = others.filter { it.kind == Eye.MACHINE }
    val up = services.count { it.level == Level.OK || it.level == Level.WARN }
    return listOfNotNull(
        if (machines.isEmpty()) null else many(machines.size, "machine"),
        when {
            services.isEmpty() -> null
            services.any { it.note == Eyes.CHECKING } -> many(services.size, "service")
            up == services.size -> if (up == 1) "1 service up" else "all $up services up"
            else -> "$up of ${services.size} services up"
        },
        if (hidden.isEmpty()) null else "${hidden.size} out of sight",
    ).joinToString(" · ")
}

/** Turning the VPN on from the dashboard. */
internal enum class VpnStep { IDLE, WAITING, FAILED }

/** The most trouble lines on the card; the rest is further down the dashboard. */
private const val MOST_LINES = 4

/** How many [days] can be looked back at. */
@Immutable
internal data class Looking(val days: Int, val onDays: (Int) -> Unit)

/**
 * How everything is, at a glance: a feather for each thing that is watched, what that means in words, and what is in
 * trouble. Picking a feather shows it in place of the words. While [asleep] nothing can be seen, so nothing is judged.
 *
 * With something to look [back] at, there is a wave of that time: sliding over it shows everything as it was.
 */
@Composable
internal fun OverviewCard(
    eyes: List<Eye>,
    headline: String,
    line: String,
    asleep: Boolean,
    look: LookBack,
    onOpen: (Eye) -> Unit,
    back: Looking? = null,
    fixing: FixState = FixState(),
    extra: @Composable ColumnScope.() -> Unit = {},
) {
    var picked by remember { mutableStateOf<String?>(null) }
    // The feather that something happened to says so. It is let go when time moves on.
    LaunchedEffect(look.news, look.at == null) { picked = look.news.minByOrNull { if (it.kind == Happening.WORSE) 0 else 1 }?.key }

    val then = remember(look.past, look.at, eyes) { look.eyes(eyes) }
    val shown = then ?: eyes
    val shut = if (then == null) asleep else look.blind
    Panel(Modifier.fillMaxWidth(), padding = 14.dp) {
        FeatherView(
            shown,
            picked,
            shut,
            onPick = { picked = it?.key },
            onOpen = onOpen,
            Modifier.widthIn(max = 520.dp).fillMaxWidth().align(Alignment.CenterHorizontally),
            waking = fixing.waking().takeIf { then == null },
        ) { if (look.at == null) null else look.knob }
        Legend(shown)
        Spacer(Modifier.height(12.dp))
        val one = shown.firstOrNull { it.key == picked && it.level != Level.NONE }
        // Next to a finger on the wave, one line stays one line.
        val lines = if (then == null) 2 else 1
        when {
            one != null -> About(one, look.saidOf(one), shut, lines) { onOpen(one) }
            then != null -> Words(
                story(then, !shut),
                if (shut) "The agent was not running." else counted(then),
                Tok.InkSubtle,
                Modifier.semantics { heading() },
                lines,
            )
            else -> Words(headline, line, Tok.InkSubtle, Modifier.semantics { heading() }, lines)
        }
        if (back != null) {
            TimelineView(look, if (shut) Level.UNKNOWN else worst(shown), Modifier.padding(top = 14.dp))
            WaveControls(look, back)
        }
        if (then != null) {
            Happenings(look, then)
        } else {
            Troubles(eyes, fixing, onOpen)
            extra()
        }
    }
}

/** What happened around the time that is looked at, and how busy the machines were. */
@Composable
private fun Happenings(look: LookBack, eyes: List<Eye>) {
    val (past, at) = (look.past ?: return) to (look.at ?: return)
    val time =
        remember(past) {
            DateTimeFormatter.ofPattern(
                if (past.to - past.from <= Rewind.DAY + 60) {
                    "HH:mm"
                } else if (past.to - past.from <= 8 * Rewind.DAY) {
                    "EEE HH:mm"
                } else {
                    "d MMM HH:mm"
                },
                Locale.ENGLISH,
            ).withZone(ZoneId.systemDefault())
        }
    Spacer(Modifier.height(10.dp))
    past.around(at, EVENTS).forEach { e -> HappeningRow(e, time, look, lines = 1) { look.go(e.at) } }
    val loads = past.loads(at)
    eyes.filter { it.kind == Eye.MACHINE && it.level != Level.NONE }.distinctBy { it.host }.forEach { m ->
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 2.dp, vertical = 5.dp).semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(6.dp).background(colorOf(m.level), CircleShape))
            Spacer(Modifier.width(9.dp))
            Text(m.name, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            val load = loads[m.host].takeIf { past.knows(at) }
            Text(
                if (load == null) "no numbers" else "CPU %2.0f%%  RAM %2.0f%%".format(load.cpu, load.memory),
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
                color = Tok.InkSubtle,
            )
        }
    }
}

/** How many events are listed while looking back. */
private const val EVENTS = 4

/** Under the words while the VPN is off: the button for it, and what to look at when that did nothing. */
@Composable
internal fun ColumnScope.VpnSwitch(step: VpnStep, onTurnOn: () -> Unit, onSetUp: () -> Unit) {
    if (step == VpnStep.FAILED) {
        Text(
            "WireGuard didn't react. Check that \"Allow remote control apps\" is on in its settings and that the tunnel's name is right. If it only works at times, set WireGuard's battery use to unrestricted.",
            style = MaterialTheme.typography.bodySmall,
            color = Tok.Warning,
            modifier = Modifier.padding(top = 10.dp),
        )
    }
    Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = onTurnOn, enabled = step != VpnStep.WAITING) { Text(if (step == VpnStep.WAITING) "Turning on…" else "Turn on VPN") }
        if (step == VpnStep.FAILED) TextButton(onClick = onSetUp) { Text("Check the setup") }
    }
}

/** What is known about something that isn't a service: its machine, if the agent says how that is. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun EyeSheet(eye: Eye, host: HostHealth?, fixing: FixState, onDismiss: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Canvas) { EyePage(eye, host, fixing) }
}

@Composable
internal fun EyePage(eye: Eye, host: HostHealth?, fixing: FixState) {
    Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 16.dp).padding(bottom = 24.dp).navigationBarsPadding()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(12.dp).background(colorOf(eye.level), CircleShape))
            Spacer(Modifier.width(10.dp))
            Text(eye.title, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
        }
        Text(
            noted(eye.note),
            style = MaterialTheme.typography.bodyMedium,
            color = if (eye.level.bad) colorOf(eye.level) else Tok.InkSubtle,
            modifier = Modifier.padding(start = 22.dp, top = 2.dp),
        )
        FixButton(eye, fixing, Modifier.padding(start = 17.dp, top = 6.dp))
        Spacer(Modifier.height(14.dp))
        if (host != null) HostHealthCard(host)
    }
}

/** One of them, and what just happened to it, or else how it is. */
@Composable
private fun About(one: Eye, said: String?, shut: Boolean, lines: Int, onOpen: () -> Unit) = Words(
    one.title,
    noted(said ?: one.note),
    if (one.level.bad && !shut) colorOf(one.level) else Tok.InkSubtle,
    Modifier.clickable(onClickLabel = "Open", onClick = onOpen),
    lines,
    open = true,
)

@Composable
private fun Words(first: String, second: String, color: Color, modifier: Modifier, lines: Int, open: Boolean = false) {
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(first, style = MaterialTheme.typography.headlineSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(second, style = MaterialTheme.typography.bodySmall, color = color, maxLines = lines, overflow = TextOverflow.Ellipsis)
        }
        if (open) Text("›", style = MaterialTheme.typography.headlineSmall, color = Tok.InkTertiary)
    }
}

/** The worst of them, or how the rest is. */
internal fun worst(eyes: List<Eye>): Level =
    eyes.map { it.level }.filter { it.bad }.maxOrNull() ?: if (eyes.any { it.level == Level.OK }) Level.OK else Level.UNKNOWN

/** How many there are, such as "3 machines, disks". A single one goes by what it is itself. */
internal fun tally(eyes: List<Eye>, name: String): String = "${eyes.size} " + when (eyes.singleOrNull()?.kind) {
    null -> name
    Eye.SERVICE -> "service"
    Eye.LOGIN, Eye.BACKUP -> "check"
    Eye.MACHINE -> "machine"
    "container", "unit" -> "container"
    else -> "disk"
}

/** How many of each kind there are, in the order their feathers lie, and whether they are fine. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Legend(eyes: List<Eye>) {
    val left = if (eyes.none { it.checked }) {
        "services"
    } else if (eyes.none { it.kind == Eye.SERVICE }) {
        "checks"
    } else {
        "services, checks"
    }
    val sides = listOf(left, "machines, disks", "containers").mapIndexed { i, name -> name to eyes.filter { it.side == i } }.filter { it.second.isNotEmpty() }
    if (sides.size < 2) return
    FlowRow(Modifier.fillMaxWidth().padding(top = 6.dp), horizontalArrangement = Arrangement.SpaceBetween) {
        sides.forEach { (name, those) ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(6.dp).background(colorOf(worst(those)), CircleShape))
                Spacer(Modifier.width(5.dp))
                Text(
                    tally(those.filter { it.level != Level.NONE }, name),
                    style = MaterialTheme.typography.labelSmall,
                    color = Tok.InkSubtle,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun Troubles(eyes: List<Eye>, fixing: FixState, onOpen: (Eye) -> Unit) {
    val bad = fixing.troubles(eyes)
    // One line more than the most is shown instead of "and 1 more".
    val shown = if (bad.size > MOST_LINES + 1) bad.take(MOST_LINES) else bad
    Column(Modifier.fillMaxWidth().animateContentSize()) {
        if (bad.isNotEmpty()) Spacer(Modifier.height(10.dp))
        shown.forEach { e -> key(e.key) { Trouble(e, fixing, onOpen) } }
        if (shown.size <
            bad.size
        ) {
            Text(
                "and ${bad.size - shown.size} more",
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkTertiary,
                modifier = Modifier.padding(start = 15.dp, top = 2.dp),
            )
        }
    }
}

/** Something in trouble, and what can be done about it. Once it was started from here, how that went. */
@Composable
private fun Trouble(e: Eye, fixing: FixState, onOpen: (Eye) -> Unit) {
    val back = fixing.efforts[e.key]?.outcome?.takeIf { it.well }
    Column(Modifier.fillMaxWidth().clickable(onClickLabel = "Open") { onOpen(e) }.padding(vertical = 5.dp)) {
        Row {
            Box(Modifier.padding(top = 6.dp).size(6.dp).background(if (back != null) Online else colorOf(e.level), CircleShape))
            Spacer(Modifier.width(9.dp))
            Text(
                buildAnnotatedString {
                    append(back?.text ?: e.title)
                    if (back == null) withStyle(SpanStyle(color = colorOf(e.level))) { append("  ${e.note}") }
                },
                style = MaterialTheme.typography.labelLarge,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        FixButton(e, fixing, Modifier.padding(start = 10.dp))
    }
}
