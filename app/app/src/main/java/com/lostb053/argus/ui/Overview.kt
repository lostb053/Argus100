package com.lostb053.argus.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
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
import androidx.compose.runtime.getValue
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
import com.lostb053.argus.net.Away
import com.lostb053.argus.net.Eye
import com.lostb053.argus.net.Eyes
import com.lostb053.argus.net.HostHealth
import com.lostb053.argus.net.Level

/** How everything is, in one line. */
internal fun headline(eyes: List<Eye>, away: Away? = null): String {
    val bad = eyes.count { it.level == Level.CRIT || it.level == Level.DOWN }
    return when {
        away == Away.OFFLINE -> "This phone is offline"
        away == Away.VPN_OFF -> "Your VPN is off"
        away == Away.ELSEWHERE -> "Out of sight from here"
        eyes.any { it.note == Eyes.CHECKING } -> "Looking around…"
        bad == 1 -> "1 thing needs your attention"
        bad > 1 -> if (bad == eyes.count { it.kind == Eye.SERVICE } && eyes.none { it.level == Level.OK }) "Nothing answers" else "$bad things need your attention"
        eyes.any { it.level == Level.WARN } -> "Worth a look"
        else -> "All is well"
    }
}

/** What that is based on, or what would help. */
internal fun subline(eyes: List<Eye>, away: Away? = null): String = when (away) {
    Away.OFFLINE -> "Nothing can be checked until it has a connection."
    Away.VPN_OFF -> "Nothing at home can be seen without it."
    Away.ELSEWHERE -> "Your services can't be reached from this network."
    null -> counted(eyes)
}

/** What there is, such as "2 machines · 16 of 17 services up". */
private fun counted(eyes: List<Eye>): String {
    val machines = eyes.filter { it.kind == Eye.MACHINE }
    val services = eyes.filter { it.kind == Eye.SERVICE }
    val up = services.count { it.level == Level.OK }
    return listOfNotNull(
        when (machines.size) { 0 -> null; 1 -> "1 machine"; else -> "${machines.size} machines" },
        when {
            services.isEmpty() -> null
            services.any { it.note == Eyes.CHECKING } -> if (services.size == 1) "1 service" else "${services.size} services"
            up == services.size -> if (up == 1) "1 service up" else "all $up services up"
            else -> "$up of ${services.size} services up"
        },
    ).joinToString(" · ")
}

/** Turning the VPN on from the dashboard. */
internal enum class VpnStep { IDLE, WAITING, FAILED }

/** The most trouble lines on the card; the rest is further down the dashboard. */
private const val MOST_LINES = 4

/**
 * How everything is, at a glance: a feather for each thing that is watched, what that means in words, and what is in
 * trouble. Picking a feather shows it in place of the words. While [asleep] nothing can be seen, so nothing is judged.
 */
@Composable
internal fun OverviewCard(eyes: List<Eye>, headline: String, line: String, asleep: Boolean, onOpen: (Eye) -> Unit, extra: @Composable ColumnScope.() -> Unit = {}) {
    var picked by remember { mutableStateOf<String?>(null) }
    Panel(Modifier.fillMaxWidth(), padding = 14.dp) {
        Tail(eyes, picked, asleep, onPick = { picked = it?.key }, onOpen = onOpen, Modifier.widthIn(max = 520.dp).fillMaxWidth().align(Alignment.CenterHorizontally))
        Spacer(Modifier.height(12.dp))
        val one = eyes.firstOrNull { it.key == picked }
        if (one == null) Words(headline, line, Tok.InkSubtle, Modifier.semantics { heading() })
        else Words(one.title, one.note.replaceFirstChar { it.uppercase() }, if (one.level.bad && !asleep) colorOf(one.level) else Tok.InkSubtle, Modifier.clickable(onClickLabel = "Open") { onOpen(one) }, open = true)
        Counters(eyes)
        Troubles(eyes, onOpen)
        extra()
    }
}

/** Under the words while the VPN is off: the button for it, and what to look at when that did nothing. */
@Composable
internal fun ColumnScope.VpnSwitch(step: VpnStep, onTurnOn: () -> Unit, onSetUp: () -> Unit) {
    if (step == VpnStep.FAILED) {
        Text("WireGuard didn't react. Check that \"Allow remote control apps\" is on in its settings and that the tunnel's name is right. If it only works at times, set WireGuard's battery use to unrestricted.",
            style = MaterialTheme.typography.bodySmall, color = Tok.Warning, modifier = Modifier.padding(top = 10.dp))
    }
    Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = onTurnOn, enabled = step != VpnStep.WAITING) { Text(if (step == VpnStep.WAITING) "Turning on…" else "Turn on VPN") }
        if (step == VpnStep.FAILED) TextButton(onClick = onSetUp) { Text("Check the setup") }
    }
}

/** What is known about something that isn't a service: its machine, if the agent says how that is. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun EyeSheet(eye: Eye, host: HostHealth?, onDismiss: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Canvas) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 16.dp).padding(bottom = 24.dp).navigationBarsPadding()) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(12.dp).background(colorOf(eye.level), CircleShape))
                Spacer(Modifier.width(10.dp))
                Text(eye.title, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            }
            Text(eye.note.replaceFirstChar { it.uppercase() }, style = MaterialTheme.typography.bodyMedium, color = if (eye.level.bad) colorOf(eye.level) else Tok.InkSubtle,
                modifier = Modifier.padding(start = 22.dp, top = 2.dp, bottom = 14.dp))
            if (host != null) HostHealthCard(host)
        }
    }
}

@Composable
private fun Words(first: String, second: String, color: Color, modifier: Modifier, open: Boolean = false) {
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(first, style = MaterialTheme.typography.headlineSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(second, style = MaterialTheme.typography.bodySmall, color = color, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        if (open) Text("›", style = MaterialTheme.typography.headlineSmall, color = Tok.InkTertiary)
    }
}

/** How many of each kind there are, and whether they are fine. */
@Composable
private fun Counters(eyes: List<Eye>) {
    val sides = listOf("Services", "Machines, disks", "Containers").mapIndexed { i, name -> name to eyes.filter { it.side == i } }.filter { it.second.isNotEmpty() }
    if (sides.size < 2) return
    Row(Modifier.fillMaxWidth().padding(top = 12.dp)) {
        sides.forEach { (name, those) ->
            val level = those.map { it.level }.filter { it.bad }.maxOrNull() ?: if (those.any { it.level == Level.OK }) Level.OK else Level.UNKNOWN
            Column(Modifier.weight(1f).semantics(mergeDescendants = true) {}) {
                Text("${those.size}", style = MaterialTheme.typography.titleLarge)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(6.dp).background(colorOf(level), CircleShape))
                    Spacer(Modifier.width(5.dp))
                    Text(name, style = MaterialTheme.typography.labelSmall, color = Tok.InkSubtle, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
private fun Troubles(eyes: List<Eye>, onOpen: (Eye) -> Unit) {
    val bad = eyes.filter { it.level.bad }.sortedByDescending { it.level }
    if (bad.isEmpty()) return
    Spacer(Modifier.height(10.dp))
    // One line more than the most is shown instead of "and 1 more".
    val shown = if (bad.size > MOST_LINES + 1) bad.take(MOST_LINES) else bad
    shown.forEach { e ->
        Row(Modifier.fillMaxWidth().clickable(onClickLabel = "Open") { onOpen(e) }.padding(vertical = 5.dp)) {
            Box(Modifier.padding(top = 6.dp).size(6.dp).background(colorOf(e.level), CircleShape))
            Spacer(Modifier.width(9.dp))
            Text(
                buildAnnotatedString {
                    append(e.title)
                    withStyle(SpanStyle(color = colorOf(e.level))) { append("  ${e.note}") }
                },
                style = MaterialTheme.typography.labelLarge, maxLines = 2, overflow = TextOverflow.Ellipsis,
            )
        }
    }
    if (shown.size < bad.size) Text("and ${bad.size - shown.size} more", style = MaterialTheme.typography.bodySmall, color = Tok.InkTertiary, modifier = Modifier.padding(start = 15.dp, top = 2.dp))
}
