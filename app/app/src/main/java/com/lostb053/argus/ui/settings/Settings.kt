package com.lostb053.argus.ui.settings

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Menu
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.newId
import com.lostb053.argus.data.orderKey
import com.lostb053.argus.data.orderNeighbour
import com.lostb053.argus.data.parts
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.net.services.KeyFetcher
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.LocalLock
import com.lostb053.argus.ui.common.Lock
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.TunnelDialog
import com.lostb053.argus.ui.overview.many
import com.lostb053.argus.ui.services.every
import com.lostb053.argus.ui.services.where

internal const val CANCEL = "Cancel"

/** A change after which the saved keys of these [services] would go to another address. Both ways save it, one without them. */
internal class NewHome(val services: List<Service>, val with: () -> Unit, val without: () -> Unit)

/** Something about to be deleted. Without a machine its services and terminals can't be found, so they can go [withIt]. */
internal class Removal(val name: String, val text: String, val alone: () -> Unit, val withIt: (() -> Unit)? = null)

/** What the settings screen has open. The dashboard uses its edit windows too. */
internal class SettingsUi {
    var editHost by mutableStateOf<Host?>(null)
    var editService by mutableStateOf<Service?>(null)
    var editSsh by mutableStateOf<SshTarget?>(null)
    var exportAsk by mutableStateOf(false)
    var pendingExport by mutableStateOf<String?>(null)
    var restoreText by mutableStateOf<String?>(null)
    var confirmReset by mutableStateOf(false)
    var fetchKeys by mutableStateOf(false)
    var editSnippets by mutableStateOf(false)
    var editTunnel by mutableStateOf(false)
    var forgetNetworks by mutableStateOf(false)
    var arrangeParts by mutableStateOf(false)
    var removing by mutableStateOf<Removal?>(null)
    var moving by mutableStateOf<NewHome?>(null)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(vm: MainViewModel, openDrawer: () -> Unit, onNeedWifiName: () -> Unit, onNeedNotifications: () -> Unit) {
    val cfg by vm.config.collectAsState()
    val view by vm.view.collectAsState()
    val alerts by vm.alerts.collectAsState()
    val networks by vm.networks.collectAsState()
    val ctx = LocalContext.current
    val ui = remember { SettingsUi() }
    val restoreLauncher = androidx.activity.compose.rememberLauncherForActivityResult(
        androidx.activity.result.contract.ActivityResultContracts.OpenDocument(),
    ) { uri ->
        if (uri != null) {
            runCatching { ctx.readText(uri) }
                .onSuccess { ui.restoreText = it }
                .onFailure { Toast.makeText(ctx, "Couldn't read: ${why(it)}", Toast.LENGTH_LONG).show() }
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("Settings") },
                navigationIcon = { IconButton(onClick = openDrawer) { Icon(Icons.Filled.Menu, "Menu") } },
            )
        },
    ) { pad ->
        LazyColumn(Modifier.padding(pad).fillMaxSize().padding(horizontal = 12.dp)) {
            hostAndServiceRows(vm, view, ui, onNeedWifiName)
            sshRows(vm, view, ui)
            alertAndSnippetRows(cfg, ui, networks, alerts) { on ->
                if (on) onNeedNotifications()
                vm.setAlerts(on)
            }
            item { LockPanel(vm) }
            backupRow(ui, onRestore = { restoreLauncher.launch(arrayOf("*/*")) })
            item {
                Header("About", "Updates come from Argus's page on GitHub. Nothing is looked up unless you ask for it.", null)
                AboutPanel(vm, onNeedNotifications)
            }
        }
    }

    EditDialogs(vm, cfg, ui, onNeedWifiName)
    BackupDialogs(vm, ui)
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
    if (ui.arrangeParts) ArrangeDialog(vm) { ui.arrangeParts = false }
    if (ui.confirmReset) ResetDialog(vm) { ui.confirmReset = false }
}

internal fun hostAddresses(h: Host): String = h.addresses.filter { it.address.isNotBlank() }.sortedBy { it.priority }.joinToString(" or ") { it.address }

private fun hostLine(h: Host): String = h.addresses.sortedBy { it.priority }.joinToString("  ›  ") {
    "${it.label.ifBlank { "#${it.priority}" }}: ${it.address}" + if (it.ssid.isNotBlank()) " (${it.ssid})" else ""
}

private fun serviceLine(vm: MainViewModel, cfg: Config, s: Service): String {
    val key = when {
        com.lostb053.argus.net.services.KeyFetcher.usable(s.apiKey) -> " · key set"
        s.apiKey.isNotBlank() -> " · key invalid"
        else -> ""
    }
    val brings = vm.servicesFrom(s.id).let { if (it > 0) " · brings $it services" else "" }
    return "${cfg.host(s.hostId)?.name ?: "?"} · ${s.scheme}:${s.port}${s.path} · ${s.type.label}$key$brings"
}

private fun sshLine(cfg: Config, t: SshTarget): String =
    "${t.username}@${cfg.host(t.hostId)?.name ?: "?"}:${t.port}" + if (t.savePassword && t.password.isNotEmpty()) " · password saved" else ""

/** Also lists what the agents bring, so it can be arranged, but that is changed on the agent. */
private fun LazyListScope.hostAndServiceRows(vm: MainViewModel, cfg: Config, ui: SettingsUi, onNeedWifiName: () -> Unit) {
    item {
        Header(
            "Machines",
            "Where your services are reached. The addresses of a machine are tried from the top. Tie an address to your home Wi-Fi name to prefer it there.",
        ) { ui.editHost = Host(newId(), "", listOf(Address("Home Wi-Fi", "", 1), Address("VPN", "", 2))) }
    }
    items(cfg.hosts, key = { "h" + it.id }) { h ->
        val agent = vm.agentOf(h.id)
        Row2(h.name, hostLine(h) + fromAgent(agent), mover(vm, cfg, h.orderKey), agent) { ui.editHost = h }
    }
    item { WifiNameRow(vm, onNeedWifiName) }
    item { PairAgentPanel(vm) }
    item {
        Header("Services", "Port, path and optional API key per service. The arrows, or dragging a card on the overview, change the order.") {
            ui.editService = Service(newId(), "", ServiceType.GENERIC, cfg.hosts.firstOrNull()?.id.orEmpty(), "http", 80)
        }
    }
    val byHost = cfg.services.sortedBy { s -> cfg.hosts.indexOfFirst { it.id == s.hostId } }
    items(byHost, key = { "s" + it.id }) { s ->
        val agent = vm.agentOf(s.id)
        Row2(s.name, serviceLine(vm, cfg, s) + fromAgent(agent), mover(vm, cfg, s.orderKey), agent) { ui.editService = s }
    }
    item {
        Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp, onClick = { ui.fetchKeys = true }) {
            Text("Fetch API keys automatically", style = MaterialTheme.typography.labelLarge, color = Tok.Primary)
            Text(
                "Log in once and Argus reads the keys from Sonarr, Radarr, Prowlarr, SABnzbd and Jellyfin, and checks your AdGuard and Navidrome logins.",
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkSubtle,
            )
        }
    }
}

/** Asks for the permission to read the name of the Wi-Fi, as long as it is missing. */
@Composable
private fun WifiNameRow(vm: MainViewModel, onAsk: () -> Unit) {
    val ctx = LocalContext.current
    val network by vm.network.collectAsState() // it is looked at again once the question was answered
    val may = remember(network) { ContextCompat.checkSelfPermission(ctx, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED }
    if (may) return
    Column {
        Text(
            "To tell your Wi-Fi from others by its name, Android asks for the location permission. Argus doesn't use your location.",
            style = MaterialTheme.typography.bodySmall,
            color = Tok.InkSubtle,
        )
        OutlinedButton(onClick = onAsk) { Text("Allow reading Wi-Fi name") }
    }
}

private fun LazyListScope.sshRows(vm: MainViewModel, cfg: Config, ui: SettingsUi) {
    item {
        Header("SSH terminals", "Passwords are only stored if you tick Save.") {
            ui.editSsh = SshTarget(newId(), "", cfg.hosts.firstOrNull()?.id.orEmpty(), 22, "")
        }
    }
    items(cfg.ssh, key = { "t" + it.id }) { t ->
        Row2(t.name, sshLine(cfg, t), mover(vm, cfg, t.orderKey)) { ui.editSsh = t }
    }
}

private fun LazyListScope.alertAndSnippetRows(
    cfg: Config,
    ui: SettingsUi,
    networks: Pair<Set<String>, Set<String>>,
    alerts: Boolean,
    onAlerts: (Boolean) -> Unit,
) {
    item {
        Header(
            "Alerts",
            "Checks every 15 minutes and notifies you when something goes down or comes back. Skipped when nothing at all is reachable (e.g. VPN off). An Argus Agent is only asked what it found. While this is off, nothing runs in the background unless you added services to this phone yourself; those are checked for their uptime history.",
            null,
        )
        Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Notify on down / back up", style = MaterialTheme.typography.labelLarge, modifier = Modifier.weight(1f))
                Switch(alerts, onAlerts)
            }
        }
    }
    item {
        Header("VPN", "When nothing at home answers because the VPN is off, the overview says so and can turn on a WireGuard tunnel.", null)
        Row2("WireGuard tunnel", cfg.vpnTunnel.ifBlank { "Not set" }) { ui.editTunnel = true }
    }
    item {
        val (mine, others) = networks
        Header("Networks for keys", "Keys of services without HTTPS are only sent in networks that you called yours, and through a VPN.", null)
        Row2(
            mine.joinToString { KeyRoad.nameOf(it) }.ifEmpty { "None yet" },
            if (others.isEmpty()) "Argus asks when a key would be sent over a new one" else "Not yours: " + others.joinToString { KeyRoad.nameOf(it) },
        ) { ui.forgetNetworks = true }
    }
    item {
        Header("Overview", "Tap a title there to fold its section. Hold it, or tap here, to change the order.", null)
        Row2("Order of the sections", cfg.parts().joinToString("  ·  ") { it.title }) { ui.arrangeParts = true }
    }
    item {
        Header("Terminal snippets", "Shown under Snippets in the terminal, to put into the line or to run at once. One command per line.") {
            ui.editSnippets = true
        }
        Row2(many(cfg.snippets.size, "snippet"), cfg.snippets.joinToString("  ·  ")) { ui.editSnippets = true }
    }
}

@Composable
private fun LockPanel(vm: MainViewModel) {
    val lock = LocalLock.current
    Header("Lock", "Terminals, scripts and Stop always ask for your fingerprint or PIN, unless you gave it a moment ago.", null)
    Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text("Ask when Argus opens", style = MaterialTheme.typography.labelLarge)
                Text(
                    if (lock.canAsk()) "Also after a minute in another app. Alerts still come." else "Set up a screen lock in Android first.",
                    style = MaterialTheme.typography.bodySmall,
                    color = Tok.InkSubtle,
                )
            }
            Switch(
                vm.guard.wanted,
                { on -> lock.ask(if (on) "To lock Argus" else "To take the lock off") { vm.setLock(on) } },
                enabled = lock.canAsk() || vm.guard.wanted,
            )
        }
    }
}

private fun LazyListScope.backupRow(ui: SettingsUi, onRestore: () -> Unit) {
    item {
        Spacer(Modifier.width(1.dp).padding(8.dp))
        HorizontalDivider()
        Column(Modifier.padding(vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("BACKUP", style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle)
            Text(
                "Password-encrypted file with everything: machines, services, API keys, SSH logins and snippets.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = { ui.exportAsk = true }) { Text("Export backup") }
                OutlinedButton(onClick = onRestore) { Text("Restore backup") }
            }
            TextButton(onClick = { ui.confirmReset = true }) { Text("Erase everything") }
        }
    }
}

@Composable
private fun Header(title: String, hint: String, onAdd: (() -> Unit)?) {
    Row(Modifier.fillMaxWidth().padding(top = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title.uppercase(), style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle)
            Text(hint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (onAdd != null) IconButton(onClick = onAdd) { Icon(Icons.Filled.Add, "Add", tint = Tok.InkSubtle) }
    }
}

private fun fromAgent(agent: String?): String = agent?.let { " · from $it" }.orEmpty()

/** Moves one row up or down among those it is arranged with. Null at the ends. */
internal data class Mover(val up: (() -> Unit)?, val down: (() -> Unit)?)

internal fun mover(vm: MainViewModel, cfg: Config, key: String): Mover {
    fun step(by: Int): (() -> Unit)? = cfg.orderNeighbour(key, by)?.let { { vm.move(key, it) } }
    return Mover(up = step(-1), down = step(1))
}

/** One entry of a list. One that comes from an [agent] can be moved, but says where to change it instead of opening. */
@Composable
private fun Row2(title: String, sub: String, mover: Mover? = null, agent: String? = null, onClick: () -> Unit) {
    val ctx = LocalContext.current
    val name = title.ifBlank { "(unnamed)" }
    Panel(Modifier.fillMaxWidth().padding(vertical = 3.dp), onClick = { if (agent == null) onClick() else agentToast(ctx, name, agent) }, padding = 12.dp) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(name, style = MaterialTheme.typography.labelLarge)
                Text(sub, style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle, maxLines = 2)
            }
            if (mover?.up != null || mover?.down != null) {
                MoveButton(Icons.Filled.KeyboardArrowUp, "Move $name up", mover.up)
                MoveButton(Icons.Filled.KeyboardArrowDown, "Move $name down", mover.down)
            }
        }
    }
}

@Composable
internal fun MoveButton(icon: ImageVector, label: String, onClick: (() -> Unit)?) {
    IconButton(onClick = { onClick?.invoke() }, enabled = onClick != null, modifier = Modifier.size(40.dp)) {
        Icon(icon, label, tint = if (onClick != null) Tok.InkSubtle else Tok.Surface3)
    }
}

internal fun agentToast(ctx: Context, name: String, agent: String) {
    Toast.makeText(ctx, "$name comes from $agent. Change it there, in the agent's window or on its page.", Toast.LENGTH_SHORT).show()
}
