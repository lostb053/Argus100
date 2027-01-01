package com.lostb053.argus.ui.services

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.CustomFix
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok

/** One of them and how it goes, with the ID of its [agent]. */
internal data class Runnable(val agent: String, val fix: CustomFix, val running: Boolean, val outcome: Outcome?) {
    val id: String get() = "$agent/${fix.key}"

    /** Where it runs, or how it went. */
    val line: String get() = if (running) "Running…" else outcome?.text ?: fix.host
}

/** All that the agents behind [reports] offer. What [runs] here is running, whatever an agent said a moment ago. */
internal fun runnables(reports: Map<String, Report>, runs: Map<String, Outcome?>): List<Runnable> = reports.flatMap { (agent, r) ->
    r.custom.map { f ->
        val id = "$agent/${f.key}"
        Runnable(agent, f, f.busy || id in runs && runs[id] == null, runs[id])
    }
}

/** The dashboard's "Custom fixes": what somebody wrote for their machines, each with a button that runs it. */
internal fun LazyGridScope.customSection(all: List<Runnable>, folded: Boolean, title: @Composable (String) -> Unit, onRun: (Runnable) -> Unit) {
    if (all.isEmpty()) return
    item(span = { GridItemSpan(maxLineSpan) }, key = "custom") {
        var asked by remember { mutableStateOf<Runnable?>(null) }
        Column {
            title("${all.size}")
            if (folded) return@Column
            Spacer(Modifier.height(6.dp))
            Panel(Modifier.fillMaxWidth()) { all.forEach { r -> CustomRow(r) { asked = r } } }
        }
        asked?.let { r ->
            AlertDialog(
                onDismissRequest = { asked = null },
                containerColor = Tok.Surface1,
                title = { Text("Run ${r.fix.name}?") },
                text = { Text("Its script runs on ${r.fix.host}. You can read and change it on the agent's computer.") },
                confirmButton = {
                    TextButton(onClick = {
                        asked = null
                        onRun(r)
                    }) { Text("Run") }
                },
                dismissButton = { TextButton(onClick = { asked = null }) { Text("Cancel") } },
            )
        }
    }
}

@Composable
private fun CustomRow(r: Runnable, onRun: () -> Unit) {
    val color = when {
        r.running || r.outcome == null -> Tok.InkSubtle
        r.outcome.well -> Online
        else -> Offline
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite }) {
            Text(r.fix.name, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(r.line, style = MaterialTheme.typography.bodySmall, color = color)
        }
        TextButton(onClick = onRun, enabled = !r.running) { Text("Run") }
    }
}
