package com.lostb053.argus.ui.services

import android.annotation.SuppressLint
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
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.lostb053.argus.net.agent.ByItself
import com.lostb053.argus.net.agent.Control
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.LogName
import com.lostb053.argus.net.agent.OwnFix
import com.lostb053.argus.net.agent.ServiceAction
import com.lostb053.argus.ui.common.Beat
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Pulse
import com.lostb053.argus.ui.common.Tok
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** How a service runs, with everything its agent can do about that. [fixing] is set when a button to start it is above already. */
@Composable
internal fun ControlPart(
    name: String,
    h: ServiceState,
    fixing: Boolean,
    onAction: (ServiceAction) -> Unit,
    onRun: (OwnFix) -> Unit,
    onAuto: (ByItself) -> Unit,
    onLogs: () -> Unit,
) {
    val c = h.control ?: return
    var asking by remember { mutableStateOf<ServiceAction?>(null) }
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
    ActionsPart(h, c.offers.filter { !fixing || it == ServiceAction.STOP }) { if (c.wantsAsking(it)) asking = it else onAction(it) }
    if (c.on && c.fixes.isNotEmpty()) FixesPart(c, h.doing == null, onRun)
    if (c.on && c.choices.size > 1) AutoPart(c, onAuto)
    asking?.let { action ->
        AlertDialog(
            onDismissRequest = { asking = null },
            title = { Text("${action.label} $name?") },
            text = { Text(question(c, action)) },
            confirmButton = {
                TextButton(onClick = {
                    asking = null
                    onAction(action)
                }) { Text(action.label) }
            },
            dismissButton = { TextButton(onClick = { asking = null }) { Text("Cancel") } },
        )
    }
}

private fun aboutControl(c: Control): String {
    val state = when (c.running) {
        true -> "Running"
        false -> "Stopped"
        null -> ""
    }
    return listOf(c.kindText, c.host, state).filter { it.isNotBlank() }.joinToString(" · ")
}

private fun whyNot(c: Control): String? = when {
    c.note.isNotBlank() -> c.note + "."
    !c.on -> "Fixes are switched off in the agent. Its settings switch them on."
    else -> null
}

private fun question(c: Control, action: ServiceAction): String {
    val how = if (c.kind == "program") "The agent asks ${c.name} to close, and ends it if it can't be asked or takes longer than 10 seconds. " else ""
    return how + if (action == ServiceAction.STOP) "It stays off until somebody starts it." else "Then it starts it again."
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ActionsPart(h: ServiceState, offers: List<ServiceAction>, onAction: (ServiceAction) -> Unit) {
    Column(Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }) {
        if (offers.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 6.dp)) {
                offers.forEach { d -> FilledTonalButton(onClick = { onAction(d) }, enabled = h.doing == null) { Text(d.label) } }
            }
        }
        if (h.doing != null) Pulse(if (h.doing == ServiceAction.STOP) Level.WARN else Level.OK, Beat.WAKING, Modifier.fillMaxWidth().padding(vertical = 6.dp))
        h.outcome?.let {
            Text(
                it.text.trimEnd('.') + ".",
                style = MaterialTheme.typography.bodySmall,
                color = if (it.well) Tok.Primary else Offline,
                modifier = Modifier.padding(top = 4.dp),
            )
        }
    }
}

private fun aboutByItself(c: Control): String = when {
    c.byItself == ByItself.NOTHING -> "Argus only tells you."
    c.byItself == ByItself.RESTART && c.gaveUp -> "Three tries didn't help, so it is left alone until it runs again."
    c.byItself == ByItself.RESTART -> "Ten seconds after it stops, three times at most. Not if you stop it here."
    c.gaveUp -> "That fix didn't help, so it is left alone until it runs again."
    else -> "That fix is run once, as soon as it counts as down. Not if you stop it here."
}

/** The fixes that somebody wrote for this service, each with a button that runs it. */
@Composable
private fun FixesPart(c: Control, idle: Boolean, onRun: (OwnFix) -> Unit) {
    var asked by remember { mutableStateOf<OwnFix?>(null) }
    Column(Modifier.padding(top = 10.dp)) {
        Text("Custom fixes", style = MaterialTheme.typography.bodyMedium, color = Tok.Ink)
        c.fixes.forEach { f ->
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(f.name, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = Tok.InkMuted)
                TextButton(onClick = {
                    asked = f
                }, enabled = idle && f.can, modifier = Modifier.semantics { contentDescription = "Run ${f.name}" }) { Text(ServiceAction.FIX.label) }
            }
        }
    }
    asked?.let { f ->
        AlertDialog(
            onDismissRequest = { asked = null },
            title = { Text("Run ${f.name}?") },
            text = { Text("Its script runs on ${c.host}. You can read and change it on the agent's computer.") },
            confirmButton = {
                TextButton(onClick = {
                    asked = null
                    onRun(f)
                }) { Text(ServiceAction.FIX.label) }
            },
            dismissButton = { TextButton(onClick = { asked = null }) { Text("Cancel") } },
        )
    }
}

/** One of them at most is ever on. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AutoPart(c: Control, onAuto: (ByItself) -> Unit) {
    Column(Modifier.padding(top = 10.dp)) {
        Text("When it goes down", style = MaterialTheme.typography.bodyMedium, color = Tok.Ink)
        Text(aboutByItself(c), style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
        FlowRow(Modifier.selectableGroup(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            c.choices.forEach { w ->
                FilterChip(
                    selected = w == c.byItself,
                    onClick = { onAuto(w) },
                    label = { Text(w.label) },
                    modifier = Modifier.semantics { role = Role.RadioButton },
                )
            }
        }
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
internal fun LogPart(name: String, logs: List<LogName>, page: LogPage, onPick: (String) -> Unit, first: LogSearch = LogSearch()) {
    var search by remember { mutableStateOf(first) }
    val want = remember(search) { runCatching { search.regex() } }
    Column(Modifier.fillMaxHeight(0.92f).padding(horizontal = 16.dp).navigationBarsPadding()) {
        Text("Logs of $name", style = MaterialTheme.typography.titleLarge, color = Tok.Ink)
        if (logs.size > 1) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                logs.forEach { l -> FilterChip(selected = l.id == page.id, onClick = { onPick(l.id) }, label = { Text(l.name) }) }
            }
        }
        OutlinedTextField(
            search.words,
            { search = search.copy(words = it) },
            singleLine = true,
            isError = want.isFailure,
            modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
            label = {
                Text(
                    if (want.isFailure) {
                        "Not a complete regular expression yet"
                    } else if (search.pattern) {
                        "Lines that match"
                    } else {
                        "Only lines with"
                    },
                )
            },
            trailingIcon = {
                FilterChip(
                    selected = search.pattern,
                    onClick = { search = search.copy(pattern = !search.pattern) },
                    label = { Text(".*", fontFamily = Mono) },
                    modifier = Modifier.padding(end = 8.dp).semantics { contentDescription = "Regular expression" },
                )
            },
        )
        Box(Modifier.fillMaxWidth().weight(1f).background(Tok.Canvas, RoundedCornerShape(10.dp)).padding(vertical = 8.dp)) { Lines(page, want.getOrNull()) }
        Spacer(Modifier.height(12.dp))
    }
}

/** What is looked for in a log. */
internal data class LogSearch(val words: String = "", val pattern: Boolean = false) {
    /** Null to have every line. Throws while a pattern isn't complete. */
    fun regex(): Regex? = words.trim().takeIf { it.isNotEmpty() }?.let { Regex(if (pattern) it else Regex.escape(it), RegexOption.IGNORE_CASE) }
}

/** Starts at the end. Whoever reads further up stays there when more comes. */
@SuppressLint("ProduceStateDoesNotAssignValue") // it does, but after a wait
@Composable
private fun Lines(page: LogPage, want: Regex?) {
    val text = page.text
    // A pattern can take its time, and the screen shouldn't wait for it.
    val lines by produceState<List<LogLine>?>(null, text, want) {
        value = withContext(Dispatchers.Default) {
            try {
                logLines(text.orEmpty(), want) { ensureActive() }
            } catch (_: StackOverflowError) { // Android's way to say that a pattern has too many ways to match
                emptyList()
            }
        }
    }
    val now = lines
    val said = when {
        text == null || now == null -> "Reading it…"
        !page.well -> text
        text.isEmpty() -> "There is nothing in it yet."
        now.isEmpty() -> "No line has that."
        else -> null
    }
    if (said != null || now == null) {
        Text(said.orEmpty(), style = MaterialTheme.typography.bodySmall, color = Tok.InkMuted, modifier = Modifier.padding(horizontal = 12.dp))
        return
    }
    val list = key(want) { rememberLazyListState() }
    val atEnd = !list.canScrollForward // that is before the new lines are laid out
    LaunchedEffect(now) {
        if (atEnd) list.scrollToItem(now.lastIndex)
    }
    SelectionContainer {
        LazyColumn(state = list) { items(now) { Line(it) } }
    }
}

/** One line with a shade of its own, so that a long one is still one when it is wrapped. */
@Composable
private fun Line(line: LogLine) {
    val (shade, edge) = when (line.weight) {
        LogBit.BAD -> Tok.Danger.copy(alpha = 0.14f) to Tok.Danger
        LogBit.WARNING -> Tok.Warning.copy(alpha = 0.12f) to Tok.Warning
        else -> (if (line.shaded) Tok.Surface2 else Color.Transparent) to Color.Transparent
    }
    Text(
        remember(line) { line.coloured() },
        style = MaterialTheme.typography.bodySmall.copy(fontFamily = Mono, fontSize = 11.sp, lineHeight = 16.sp),
        modifier = Modifier.fillMaxWidth().background(shade).drawBehind {
            drawRect(edge, size = Size(3.dp.toPx(), size.height))
        }.padding(horizontal = 12.dp, vertical = 1.dp),
    )
}
