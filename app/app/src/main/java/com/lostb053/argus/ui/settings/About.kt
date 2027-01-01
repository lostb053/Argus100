package com.lostb053.argus.ui.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.Updates
import com.lostb053.argus.net.services.StatusChecker
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import kotlinx.coroutines.launch
import java.io.IOException

/** The installed version, updating it, what changed in each, the privacy policy, and the licences of what it is built with. */
@Composable
internal fun AboutPanel(vm: MainViewModel, onNeedNotifications: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val installed = remember { Updates.installedVersion(ctx) }
    val daily by vm.updateCheck.collectAsState()
    var note by remember { mutableStateOf("Version $installed") }
    var found by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var changelog by remember { mutableStateOf(false) }
    var privacy by remember { mutableStateOf(false) }
    var licences by remember { mutableStateOf(false) }

    suspend fun checkOrInstall() {
        if (found.isEmpty()) {
            note = "Checking…"
            val latest = Updates.latest()
            if (Updates.isNewer(installed, latest)) {
                found = latest
                note = "Version $latest is out. You have $installed."
            } else {
                note = "Version $installed is the latest."
            }
        } else {
            note = "Downloading $found…"
            Updates.install(ctx, Updates.download(ctx, found))
            note = "Version $found is downloaded. Confirm the installation when Android asks."
        }
    }

    Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp) {
        Text(note, style = MaterialTheme.typography.labelLarge)
        OutlinedButton(enabled = !busy, modifier = Modifier.padding(top = 8.dp), onClick = {
            busy = true
            scope.launch {
                try {
                    checkOrInstall()
                } catch (
                    e: IOException,
                ) {
                    note = StatusChecker.words(e)?.let { "GitHub can't be reached: $it" } ?: e.message ?: "GitHub can't be reached"
                } finally {
                    busy = false
                }
            }
        }) { Text(if (found.isEmpty()) "Check for updates" else "Install $found") }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            TextButton(onClick = { changelog = true }) { Text("Changelog") }
            TextButton(onClick = { privacy = true }) { Text("Privacy") }
            TextButton(onClick = { licences = true }) { Text("Licences") }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Check once a day and notify me", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle, modifier = Modifier.weight(1f))
            Switch(daily, { on ->
                if (on) onNeedNotifications()
                vm.setUpdateCheck(on)
            })
        }
    }
    if (changelog) ChangelogSheet(installed) { changelog = false }
    if (privacy) PrivacySheet { privacy = false }
    if (licences) LicencesDialog { licences = false }
}

@Composable
private fun LicencesDialog(onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    val parts = remember { ctx.assets.open("licences.txt").use { it.readBytes().decodeToString() }.split("\n\n") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Licences") },
        text = {
            LazyColumn(Modifier.heightIn(max = 480.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(parts) { Text(it, style = MaterialTheme.typography.bodySmall) }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
}
