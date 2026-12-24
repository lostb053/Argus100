package com.lostb053.argus.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.lostb053.argus.net.Control
import com.lostb053.argus.net.Deed
import com.lostb053.argus.net.Level
import com.lostb053.argus.net.LogName

/** How a service runs, with everything its agent can do about that. [mending] is set when a button to start it is above already. */
@Composable
internal fun ControlPart(name: String, h: Handled, mending: Boolean, onDeed: (Deed) -> Unit, onAuto: (Boolean) -> Unit, onLogs: () -> Unit) {
    val c = h.control ?: return
    var asking by remember { mutableStateOf<Deed?>(null) }
    Spacer(Modifier.height(16.dp))
    Row(verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text("HOW IT RUNS", style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle)
            Text(c.name.ifBlank { "Not known yet" }, style = MaterialTheme.typography.bodyLarge, color = Tok.Ink)
            Text(aboutControl(c), style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
        }
        if (c.logs.isNotEmpty()) FilledTonalButton(onClick = onLogs) { Text("Logs") }
    }
    whyNot(c)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = Tok.InkMuted, modifier = Modifier.padding(top = 4.dp)) }
    DeedsPart(h, c.deeds.filter { !mending || it == Deed.STOP }) { if (c.wantsAsking(it)) asking = it else onDeed(it) }
    if (c.on && (c.canAuto || c.auto)) AutoPart(c, onAuto)
    asking?.let { deed ->
        AlertDialog(
            onDismissRequest = { asking = null },
            title = { Text("${deed.label} $name?") },
            text = { Text(question(c, deed)) },
            confirmButton = { TextButton(onClick = { asking = null; onDeed(deed) }) { Text(deed.label) } },
            dismissButton = { TextButton(onClick = { asking = null }) { Text("Cancel") } },
        )
    }
}

private fun aboutControl(c: Control): String {
    val state = when (c.running) { true -> "Running"; false -> "Stopped"; null -> "" }
    return listOf(c.kindText, c.host, state).filter { it.isNotBlank() }.joinToString(" · ")
}

private fun whyNot(c: Control): String? = when {
    c.note.isNotBlank() -> c.note + "."
    !c.on -> "Fixes are switched off in the agent. Its settings switch them on."
    else -> null
}

private fun question(c: Control, deed: Deed): String {
    val how = if (c.kind == "program") "The agent asks ${c.name} to close, and ends it if it can't be asked or takes longer than 10 seconds. " else ""
    return how + if (deed == Deed.STOP) "It stays off until somebody starts it." else "Then it starts it again."
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DeedsPart(h: Handled, deeds: List<Deed>, onDeed: (Deed) -> Unit) {
    Column(Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }) {
        if (deeds.isNotEmpty()) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 6.dp)) {
            deeds.forEach { d -> FilledTonalButton(onClick = { onDeed(d) }, enabled = h.doing == null) { Text(d.label) } }
        }
        if (h.doing != null) Pulse(if (h.doing == Deed.STOP) Level.WARN else Level.OK, Beat.WAKING, Modifier.fillMaxWidth().padding(vertical = 6.dp))
        h.outcome?.let { Text(it.text.trimEnd('.') + ".", style = MaterialTheme.typography.bodySmall, color = if (it.well) Tok.Primary else Offline, modifier = Modifier.padding(top = 4.dp)) }
    }
}

@Composable
private fun AutoPart(c: Control, onAuto: (Boolean) -> Unit) {
    Row(Modifier.padding(top = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).padding(end = 12.dp)) {
            Text("Start it again by itself", style = MaterialTheme.typography.bodyMedium, color = Tok.Ink)
            Text(
                if (c.gaveUp) "Three tries didn't help, so it is left alone until it runs again." else "Ten seconds after it stops, three times at most. Not if you stop it here.",
                style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle,
            )
        }
        Switch(checked = c.auto, onCheckedChange = onAuto)
    }
}

/** The end of the logs of a service. It goes on while it is open. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun LogSheet(name: String, logs: List<LogName>, page: LogPage, onPick: (String) -> Unit, onDismiss: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true), containerColor = Tok.Surface1) {
        LogPart(name, logs, page, onPick)
    }
}

@Composable
internal fun LogPart(name: String, logs: List<LogName>, page: LogPage, onPick: (String) -> Unit) {
    var search by remember { mutableStateOf("") }
    Column(Modifier.fillMaxHeight(0.92f).padding(horizontal = 16.dp).navigationBarsPadding()) {
        Text("Logs of $name", style = MaterialTheme.typography.titleLarge, color = Tok.Ink)
        if (logs.size > 1) Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            logs.forEach { l -> FilterChip(selected = l.id == page.id, onClick = { onPick(l.id) }, label = { Text(l.name) }) }
        }
        OutlinedTextField(search, { search = it }, label = { Text("Only lines with") }, singleLine = true, modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp))
        Box(Modifier.fillMaxWidth().weight(1f).background(Tok.Canvas, RoundedCornerShape(10.dp)).padding(10.dp)) { Lines(page, search.trim()) }
        Spacer(Modifier.height(12.dp))
    }
}

/** Starts at the end. Whoever reads further up stays there when more comes. */
@Composable
private fun Lines(page: LogPage, search: String) {
    val text = page.text
    val lines = remember(text, search) { text.orEmpty().lines().filter { search.isEmpty() || it.contains(search, ignoreCase = true) } }
    val said = when {
        text == null -> "Reading it…"
        !page.well -> text
        text.isEmpty() -> "There is nothing in it yet."
        lines.isEmpty() -> "No line has that."
        else -> null
    }
    if (said != null) {
        Text(said, style = MaterialTheme.typography.bodySmall, color = Tok.InkMuted)
        return
    }
    val list = key(search) { rememberLazyListState() }
    val atEnd = !list.canScrollForward // that is before the new lines are laid out
    LaunchedEffect(lines) {
        if (atEnd) list.scrollToItem(lines.lastIndex)
    }
    SelectionContainer {
        LazyColumn(state = list) {
            items(lines) { Text(it, style = MaterialTheme.typography.bodySmall.copy(fontFamily = Mono, fontSize = 11.sp, lineHeight = 15.sp), color = lineColor(it)) }
        }
    }
}

private val bad = Regex("""\b(error|fatal|critical|panic|err|exception)\b""", RegexOption.IGNORE_CASE)
private val worrying = Regex("""\b(warn|warning|wrn)\b""", RegexOption.IGNORE_CASE)

private fun lineColor(line: String): Color = when {
    bad.containsMatchIn(line) -> Offline
    worrying.containsMatchIn(line) -> Tok.Warning
    else -> Tok.InkMuted
}
