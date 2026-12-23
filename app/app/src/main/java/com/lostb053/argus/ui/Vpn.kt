package com.lostb053.argus.ui

import android.content.Context
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.Away
import com.lostb053.argus.net.Eye
import com.lostb053.argus.net.WireGuard

/** The card at the top of the dashboard, with a button for the VPN while that is what is missing. */
@Composable
internal fun Overview(eyes: List<Eye>, away: Away?, vm: MainViewModel, onOpen: (Eye) -> Unit) {
    val status by vm.status.collectAsState()
    val step by vm.vpnStep.collectAsState()
    val cfg by vm.config.collectAsState()
    val rewind by vm.rewind.collectAsState()
    val days by vm.days.collectAsState()
    val ctx = LocalContext.current
    var setUp by remember { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) vm.turnOnVpn() else Toast.makeText(ctx, "WireGuard only lets apps with this permission turn it on.", Toast.LENGTH_LONG).show()
    }
    // Asks for whatever is still missing, in the order it is needed.
    fun turnOn(tunnel: String) = when {
        !WireGuard.installed(ctx) -> openVpnSettings(ctx)
        tunnel.isBlank() -> setUp = true
        !WireGuard.allowed(ctx) -> permission.launch(WireGuard.PERMISSION)
        else -> vm.turnOnVpn()
    }
    OverviewCard(eyes, headline(eyes, away), subline(eyes, away), asleep = away != null || status.isEmpty(), onOpen, Looking(rewind, days, vm::lookBack)) {
        if (away == Away.VPN_OFF || away == Away.ELSEWHERE && cfg.vpnTunnel.isNotBlank()) VpnSwitch(step, { turnOn(cfg.vpnTunnel) }, { setUp = true })
    }
    if (setUp) TunnelDialog(cfg.vpnTunnel, "Turn on", onDismiss = { setUp = false }) { name ->
        setUp = false
        vm.update(vm.config.value.copy(vpnTunnel = name))
        if (name.isNotEmpty()) turnOn(name)
    }
}

private fun openVpnSettings(ctx: Context) = try {
    ctx.startActivity(WireGuard.systemSettings())
} catch (_: android.content.ActivityNotFoundException) {
    Toast.makeText(ctx, "Turn your VPN on in its own app.", Toast.LENGTH_LONG).show()
}

/** Asks for the name of the tunnel, and says what WireGuard needs before it listens to other apps. */
@Composable
internal fun TunnelDialog(name: String, ok: String, onDismiss: () -> Unit, onOk: (String) -> Unit) {
    val ctx = LocalContext.current
    var tunnel by remember { mutableStateOf(name) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Turn on WireGuard from here") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("1. In WireGuard's settings, switch on \"Allow remote control apps\".", style = MaterialTheme.typography.bodyMedium)
                Text("2. Type the name of your tunnel as WireGuard shows it.", style = MaterialTheme.typography.bodyMedium)
                OutlinedTextField(tunnel, { tunnel = it }, label = { Text("Tunnel") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
        },
        confirmButton = { TextButton(onClick = { onOk(tunnel.trim()) }) { Text(ok) } },
        dismissButton = {
            Row {
                WireGuard.appIntent(ctx)?.let { app -> TextButton(onClick = { ctx.startActivity(app) }) { Text("Open WireGuard") } }
                TextButton(onClick = onDismiss) { Text("Cancel") }
            }
        },
    )
}
