package com.lostb053.argus.ui.services

import android.text.format.DateFormat
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.alerts.Pauses
import com.lostb053.argus.data.Service
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.Tok
import java.util.Date

/** Silences the alerts of this phone about [s], or about all of [host], for a while. Shown only when alerts are on. */
@Composable
internal fun PausePart(vm: MainViewModel, s: Service, host: String?) {
    val alerts by vm.alerts.collectAsState()
    val pauses by vm.pauses.collectAsState()
    var asking by remember { mutableStateOf(false) }
    val until = Pauses.until(pauses, s, System.currentTimeMillis())
    if (!alerts && until == null) return
    val ctx = LocalContext.current
    Row(Modifier.fillMaxWidth().padding(top = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text("Alerts on this phone", style = MaterialTheme.typography.bodyMedium, color = Tok.Ink)
            Text(
                if (until == null) "On" else "Paused until ${DateFormat.getTimeFormat(ctx).format(Date(until))}",
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkSubtle,
            )
        }
        if (until == null) {
            TextButton(onClick = { asking = true }) { Text("Pause") }
        } else {
            TextButton(onClick = {
                vm.pause(s.id, null)
                vm.pause(Pauses.keyOfHost(s.hostId), null)
            }) { Text("Resume") }
        }
    }
    if (asking) {
        PauseDialog(s, host, onDismiss = { asking = false }) { key, hours ->
            asking = false
            vm.pause(key, hours)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PauseDialog(s: Service, host: String?, onDismiss: () -> Unit, onPause: (String, Int) -> Unit) {
    var hours by remember { mutableIntStateOf(Pauses.hours.first()) }
    var all by remember { mutableStateOf(false) }

    @Composable
    fun Pick(label: String, on: Boolean, pick: () -> Unit) =
        FilterChip(selected = on, onClick = pick, label = { Text(label) }, modifier = Modifier.semantics { role = Role.RadioButton })
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Pause alerts") },
        text = {
            Column {
                Text("For when you work on it. This phone says nothing about it until then.", style = MaterialTheme.typography.bodySmall)
                FlowRow(Modifier.selectableGroup().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Pauses.hours.forEach { h -> Pick(if (h == 1) "1 hour" else "$h hours", h == hours) { hours = h } }
                }
                if (host != null) {
                    FlowRow(Modifier.selectableGroup(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Pick(s.name, !all) { all = false }
                        Pick("Everything on $host", all) { all = true }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = { onPause(if (all) Pauses.keyOfHost(s.hostId) else s.id, hours) }) { Text("Pause") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
