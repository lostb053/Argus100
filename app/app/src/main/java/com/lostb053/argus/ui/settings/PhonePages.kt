package com.lostb053.argus.ui.settings

import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import com.lostb053.argus.data.Config
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.LineIcons
import com.lostb053.argus.ui.common.LocalLock
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.TunnelDialog

/** How the way home is set, in one line. */
internal fun networkLine(tunnel: String, mine: Set<String>): String = listOf(
    if (tunnel.isBlank()) "No tunnel set" else "Tunnel $tunnel",
    if (mine.isEmpty()) "no network is yours yet" else "yours: " + mine.joinToString { KeyRoad.nameOf(it) },
).joinToString(", ")

@Composable
internal fun AlertSwitch(vm: MainViewModel, onNeedNotifications: () -> Unit, icon: ImageVector? = null, onMore: (() -> Unit)? = null) {
    val alerts by vm.alerts.collectAsState()
    SwitchLine("Alerts", "When something goes down", alerts, icon, onMore = onMore) { on ->
        if (on) onNeedNotifications()
        vm.setAlerts(on)
    }
}

@Composable
internal fun LockSwitch(vm: MainViewModel) {
    val lock = LocalLock.current
    SwitchLine(
        "Ask when Argus opens",
        if (lock.canAsk()) "Terminals, scripts and Stop always ask" else "Set up a screen lock in Android first",
        vm.guard.wanted,
        LineIcons.Lock,
        enabled = lock.canAsk() || vm.guard.wanted,
    ) { on -> lock.ask(if (on) "To lock Argus" else "To take the lock off") { vm.setLock(on) } }
}

@Composable
internal fun AlertsPage(vm: MainViewModel, onNeedNotifications: () -> Unit) {
    Group { AlertSwitch(vm, onNeedNotifications) }
    Hint(
        "Argus looks every 15 minutes, and also says when it is over. It stays quiet when nothing at all can be reached, for example with the VPN off. An agent is only asked what it found.",
    )
    Title("While alerts are off")
    Hint("Nothing runs in the background, unless you added services to this phone yourself. Argus keeps checking those for their uptime.")
}

@Composable
internal fun NetworkPage(vm: MainViewModel, cfg: Config, ui: SettingsUi, onNeedWifiName: () -> Unit) {
    val (mine, others) = vm.networks.collectAsState().value
    Title("VPN")
    Group { Line("WireGuard tunnel", cfg.vpnTunnel.ifBlank { "Not set" }, LineIcons.Network, leads = true) { ui.editTunnel = true } }
    Hint("When nothing at home answers because the VPN is off, the overview says so and can turn this tunnel on.")
    Title("Your networks")
    Group {
        if (mine.isEmpty() && others.isEmpty()) Line("None yet", "Argus asks when a key would be sent over a new one")
        mine.forEachIndexed { i, id ->
            if (i > 0) Rule()
            Line(KeyRoad.nameOf(id), "Keys may be sent here")
        }
        others.forEachIndexed { i, id ->
            if (i > 0 || mine.isNotEmpty()) Rule()
            Line(KeyRoad.nameOf(id), "Not yours, so no keys are sent here")
        }
        if (mine.isNotEmpty() || others.isNotEmpty()) {
            Rule()
            Line("Forget networks", "Argus asks again about each", color = Tok.Primary) { ui.forgetNetworks = true }
        }
    }
    Hint("Without HTTPS, keys are only sent in networks that you called yours, and through a VPN.")
    WifiNameRow(vm, onNeedWifiName)
}

@Composable
internal fun SnippetsPage(cfg: Config, ui: SettingsUi) {
    Group {
        cfg.snippets.forEach {
            Line(it)
            Rule()
        }
        Line(if (cfg.snippets.isEmpty()) "Add commands" else "Change them", color = Tok.Primary) { ui.editSnippets = true }
    }
    Hint("You find them under Snippets in a terminal, to put into the line or to run at once.")
}

@Composable
internal fun BackupPage(ui: SettingsUi) {
    val ctx = LocalContext.current
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            runCatching { ctx.readText(uri) }
                .onSuccess { ui.restoreText = it }
                .onFailure { Toast.makeText(ctx, "Couldn't read: ${why(it)}", Toast.LENGTH_LONG).show() }
        }
    }
    Title("Backup")
    Group {
        Line("Export a backup", "A file with everything, locked with a password", LineIcons.Backup) { ui.exportAsk = true }
        Rule()
        Line("Restore a backup", "Replaces your current setup", Icons.Filled.Refresh) { picker.launch(arrayOf("*/*")) }
    }
    Hint("It holds your machines, services, API keys, SSH logins and snippets.")
    Title("Reset")
    Group { Line("Erase everything", "Machines, services, keys and logins on this phone", color = Tok.Danger) { ui.confirmReset = true } }
}

/** What the pages of this file and the services open. */
@Composable
internal fun PageDialogs(vm: MainViewModel, cfg: Config, ui: SettingsUi) {
    if (ui.forgetNetworks) {
        AlertDialog(
            onDismissRequest = { ui.forgetNetworks = false },
            title = { Text("Ask again about every network?") },
            text = { Text("Argus forgets which networks are yours, and asks the next time a key would be sent without HTTPS.") },
            confirmButton = {
                TextButton(onClick = {
                    vm.forgetKeyNetworks()
                    ui.forgetNetworks = false
                }) { Text("Forget them") }
            },
            dismissButton = { TextButton(onClick = { ui.forgetNetworks = false }) { Text(CANCEL) } },
        )
    }
    if (ui.fetchKeys) FetchKeysDialog(vm) { ui.fetchKeys = false }
    if (ui.editSnippets) SnippetsDialog(vm, cfg) { ui.editSnippets = false }
    if (ui.editTunnel) {
        TunnelDialog(cfg.vpnTunnel, "Save", onDismiss = { ui.editTunnel = false }) {
            vm.update(cfg.copy(vpnTunnel = it))
            ui.editTunnel = false
        }
    }
    if (ui.confirmReset) ResetDialog(vm) { ui.confirmReset = false }
}
