package com.lostb053.argus.ui.overview

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.HostHealth
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.net.agent.UnitHealth
import com.lostb053.argus.net.services.StatusChecker.humanBytes
import com.lostb053.argus.ui.common.Badge
import com.lostb053.argus.ui.common.LoadChart
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.services.facts

/** Every host the configured agents report, as (service id, host). */
internal fun agentHosts(cfg: Config, reports: Map<String, Report>): List<Pair<String, HostHealth>> =
    cfg.services.filter { it.type == ServiceType.AGENT }.flatMap { s -> reports[s.id]?.hosts.orEmpty().map { s.id to it } }

/** The dashboard's "Machines": a title with the healthy count, then one full-width card for each. */
internal fun LazyGridScope.healthSection(hosts: List<Pair<String, HostHealth>>, folded: Boolean, title: @Composable (String) -> Unit) {
    if (hosts.isEmpty()) return
    val healthy = hosts.count { (_, h) -> h.ok && h.issues.isEmpty() }
    item(span = { GridItemSpan(maxLineSpan) }, key = "health") { title("$healthy/${hosts.size}") }
    if (folded) return
    items(hosts, key = { (sid, h) -> "hh-$sid-${h.name}" }, span = { GridItemSpan(maxLineSpan) }) { (_, h) -> HostHealthCard(h) }
}

/** Colour for a usage bar: sea green when fine, amber from 80%, red from 90%. */
private fun level(pct: Double): Color = when {
    pct >= Agent.CRIT_PERCENT -> Tok.Danger
    pct >= Agent.WARN_PERCENT -> Tok.Warning
    else -> Tok.Primary
}

/** One host reported by argus-agent: CPU, memory and every disk. Numbers are dimmed when stale. */
@Composable
internal fun HostHealthCard(h: HostHealth) {
    val issues = h.issues.size
    val accent = accentFor(h, issues)
    val state = when {
        !h.ok -> "not reporting"
        issues > 0 -> "$issues issue(s)"
        else -> "healthy"
    }
    Panel(Modifier.fillMaxWidth().semantics(mergeDescendants = true) { stateDescription = state }, padding = 12.dp, accent = accent) {
        HealthHeader(h, accent)
        HealthSubline(h)
        if (h.ok) h.issues.forEach { Note(it.removePrefix(h.name).trim(), Tok.Danger) }
        if (h.hasData) HealthMeters(h)
        h.load?.takeIf { it.points.size > 1 }?.let { LoadChart(it, Modifier.padding(start = 15.dp, top = 4.dp, bottom = 10.dp)) }
        HealthExtras(h)
    }
}

/** Drives in one line each, the containers, and the services in one line; the ones in trouble are already among the issues. */
@Composable
private fun HealthExtras(h: HostHealth) {
    h.drives.forEach { d ->
        Row(Modifier.padding(start = 15.dp, bottom = 3.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(
                Modifier.size(5.dp).background(
                    when (d.ok) {
                        true -> if (d.worn) Tok.Warning else Online
                        false -> Offline
                        null -> Tok.InkTertiary
                    },
                    CircleShape,
                ),
            )
            Spacer(Modifier.width(6.dp))
            Text(
                d.name,
                style = MaterialTheme.typography.labelSmall,
                color = Tok.InkMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                d.facts,
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
                color = Tok.InkTertiary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
    val (containers, services) = h.units.partition { it.container }
    if (containers.isNotEmpty()) Containers(h.name, containers)
    val line = listOfNotNull(
        if (services.isEmpty()) null else "${services.count { it.up }}/${services.size} services up",
        h.reliability.takeIf {
            it.isNotEmpty()
        }?.joinToString(", ", postfix = " over 7 days") { (route, pct) -> "${if (route == "ssh") "SSH" else route} ${"%.1f".format(pct)}%" },
    ).joinToString(" · ")
    if (line.isNotEmpty()) Note(line, Tok.InkSubtle)
}

/** How many containers are up. Tap to see each one; those in trouble and stopped ones come first. */
@Composable
private fun Containers(host: String, containers: List<UnitHealth>) {
    var open by rememberSaveable(host) { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().clickable(onClickLabel = if (open) "Hide containers" else "Show containers") { open = !open }
            .padding(start = 15.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text("Containers", style = MaterialTheme.typography.labelMedium, color = Tok.InkMuted, modifier = Modifier.weight(1f))
        Text(
            "${containers.count { it.up }}/${containers.size} up  ${if (open) "▴" else "▾"}",
            style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
            color = Tok.InkTertiary,
        )
    }
    if (open) containers.sortedWith(compareBy({ !it.trouble }, { it.up }, { it.name })).forEach { ContainerRow(it) }
}

@Composable
private fun ContainerRow(c: UnitHealth) {
    val color = when {
        c.trouble -> Tok.Warning
        c.up -> Online
        c.watched -> Offline
        else -> Tok.InkTertiary
    }
    Row(Modifier.fillMaxWidth().padding(start = 15.dp, bottom = 10.dp).semantics(mergeDescendants = true) {}) {
        Box(Modifier.padding(top = 6.dp).size(5.dp).background(color, CircleShape))
        Spacer(Modifier.width(8.dp))
        Column(Modifier.weight(1f)) {
            Text(c.name, style = MaterialTheme.typography.labelMedium, color = Tok.Ink, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(c.facts, style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono), color = Tok.InkSubtle)
            if (c.origin.isNotEmpty()) {
                Text(
                    c.origin,
                    style = MaterialTheme.typography.labelSmall,
                    color = Tok.InkTertiary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun Note(text: String, color: Color) {
    Text(text, style = MaterialTheme.typography.labelSmall, color = color, modifier = Modifier.padding(start = 15.dp, top = 3.dp))
}

private fun accentFor(h: HostHealth, issues: Int): Color = when {
    !h.ok -> Offline
    issues > 0 -> Tok.Warning
    else -> Online
}

@Composable
private fun HealthHeader(h: HostHealth, accent: Color) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(7.dp).background(accent, CircleShape))
        Spacer(Modifier.width(8.dp))
        Text(h.name, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Spacer(Modifier.width(8.dp))
        Badge(
            when (h.source) {
                "ssh" -> "via SSH"
                "agent" -> "via agent"
                else -> "local"
            },
            color = if (h.source == "ssh") Tok.Sky else Tok.InkSubtle,
        )
        Spacer(Modifier.weight(1f))
        if (h.uptimeSec >
            0
        ) {
            Text("up " + Agent.uptimeText(h.uptimeSec), style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono), color = Tok.InkTertiary)
        }
    }
}

/** Platform and hostname when healthy; the error and the age of the data when not. */
private fun sublineText(h: HostHealth): String = if (h.ok) {
    listOf(h.platform, h.hostname).filter { it.isNotBlank() }.distinct().joinToString(" · ")
} else {
    listOfNotNull(h.error ?: "not reporting", h.lastOkAt?.let { "data from " + it.take(16).replace('T', ' ') }).joinToString(" · ")
}

@Composable
private fun HealthSubline(h: HostHealth) {
    val sub = sublineText(h)
    if (sub.isBlank()) return
    Text(
        sub,
        style = MaterialTheme.typography.labelSmall,
        color = if (h.ok) Tok.InkSubtle else Offline,
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = 15.dp, top = 3.dp),
    )
}

@Composable
private fun HealthMeters(h: HostHealth) {
    val stale = !h.ok
    Column(Modifier.padding(start = 15.dp, top = 10.dp)) {
        h.cpuPercent?.let { Meter("CPU", if (h.cores > 0) "${h.cores} cores" else "", it, stale) }
        h.memPercent?.let { Meter("RAM", "${humanBytes(h.memUsed)} / ${humanBytes(h.memTotal)}", it, stale) }
        h.disks.forEach { d ->
            Meter(d.mount, "${humanBytes(d.used)} / ${humanBytes(d.total)}", d.percent, stale)
            // Sooner than the agent warns, which is a week ahead.
            d.soon?.takeIf { !stale }?.let { soon ->
                Text(
                    soon.replaceFirstChar { it.uppercase() },
                    style = MaterialTheme.typography.labelSmall,
                    color = if ((d.fullInDays ?: 0.0) <= 7) Tok.Warning else Tok.InkSubtle,
                    modifier = Modifier.padding(bottom = 8.dp),
                )
            }
        }
    }
}

@Composable
private fun Meter(label: String, value: String, pct: Double, stale: Boolean) {
    val color = level(pct).let { if (stale) it.copy(alpha = 0.4f) else it }
    Column(Modifier.fillMaxWidth().padding(bottom = 8.dp).semantics(mergeDescendants = true) { contentDescription = "$label ${pct.toInt()} percent, $value" }) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                label,
                style = MaterialTheme.typography.labelMedium,
                color = Tok.InkMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(value, style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono), color = Tok.InkTertiary)
            Spacer(Modifier.width(8.dp))
            Text(
                "%.0f%%".format(pct),
                style = MaterialTheme.typography.labelMedium.copy(fontFamily = Mono),
                color = if (pct >= Agent.WARN_PERCENT && !stale) level(pct) else Tok.InkSubtle,
            )
        }
        Box(Modifier.padding(top = 4.dp).fillMaxWidth().height(4.dp).background(Tok.Surface3, RoundedCornerShape(2.dp))) {
            Box(Modifier.fillMaxWidth((pct / 100).toFloat().coerceIn(0f, 1f)).fillMaxHeight().background(color, RoundedCornerShape(2.dp)))
        }
    }
}
