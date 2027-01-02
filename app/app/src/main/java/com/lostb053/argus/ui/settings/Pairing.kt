package com.lostb053.argus.ui.settings

import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import com.lostb053.argus.data.Service
import com.lostb053.argus.net.agent.PairingCode
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.FormDialog
import com.lostb053.argus.ui.common.LineIcons
import com.lostb053.argus.ui.common.Tok

/** Connects an argus-agent by scanning the QR code it shows. */
@Composable
internal fun ConnectPage(vm: MainViewModel) {
    val ctx = LocalContext.current
    var typing by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<PairResult?>(null) }
    fun pair(text: String) {
        val code = PairingCode.parse(text)
        if (code == null) {
            Toast.makeText(ctx, "That is not an Argus Agent code", Toast.LENGTH_LONG).show()
        } else {
            vm.pair(code) { result = it }
        }
    }
    val scanner = rememberLauncherForActivityResult(ScanContract()) { r -> r.contents?.let(::pair) }
    Hint("On the agent's computer, open its window and choose Phone. It shows a code.")
    Group {
        Line("Scan the code", icon = LineIcons.Scan, color = Tok.Primary) {
            scanner.launch(
                ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("Scan the code that the agent shows")
                    .setBeepEnabled(false).setOrientationLocked(false),
            )
        }
        Rule()
        Line("Paste the code", icon = LineIcons.Snippets, color = Tok.Primary) { typing = true }
    }
    Hint("No window there? Open the agent's page and choose Access, or run argus-agent pair.")
    Hint("Argus then gets the health of your machines, your services with their uptime, and, if you allow it there, terminals and shared keys.")
    if (typing) {
        PasteDialog(onDismiss = { typing = false }) {
            typing = false
            pair(it)
        }
    }
    result?.let { r ->
        PairResultDialog(r, onDismiss = { result = null }) {
            vm.removeServices(r.replaceable)
            result = null
        }
    }
}

/** How pairing went. [replaceable] are the phone's own services that the agent covers too. */
data class PairResult(val message: String, val replaceable: List<Service> = emptyList())

@Composable
private fun PasteDialog(onDismiss: () -> Unit, onOk: (String) -> Unit) {
    var text by remember { mutableStateOf("") }
    FormDialog(
        onDismiss = onDismiss,
        title = { Text("Paste agent code") },
        confirm = { TextButton(enabled = text.isNotBlank(), onClick = { onOk(text) }) { Text("Connect") } },
        cancel = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    ) { OutlinedTextField(text, { text = it }, label = { Text("argus-agent://…") }, singleLine = true, modifier = Modifier.fillMaxWidth()) }
}

@Composable
private fun PairResultDialog(r: PairResult, onDismiss: () -> Unit, onReplace: () -> Unit) {
    val names = r.replaceable.joinToString { it.name }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Argus Agent") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(r.message)
                if (names.isNotEmpty()) {
                    Text(
                        "You also set these up here: $names. Remove those copies and use the agent's?",
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
        },
        confirmButton = {
            if (names.isEmpty()) {
                TextButton(onClick = onDismiss) { Text("OK") }
            } else {
                TextButton(onClick = onReplace) { Text("Use the agent's") }
            }
        },
        dismissButton = { if (names.isNotEmpty()) TextButton(onClick = onDismiss) { Text("Keep both") } },
    )
}
