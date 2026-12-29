package com.lostb053.argus.ui

import androidx.compose.material.icons.filled.Menu
import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenu
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ExposedDropdownMenuAnchorType
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.runtime.toMutableStateList
import androidx.compose.ui.Alignment
import androidx.core.content.ContextCompat
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Backup
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.newId
import com.lostb053.argus.data.orderKey
import com.lostb053.argus.data.parts
import com.lostb053.argus.data.orderNeighbour
import com.lostb053.argus.net.AgentServices
import com.lostb053.argus.net.KeyFetcher
import com.lostb053.argus.net.KeyRoad
import com.lostb053.argus.net.Pin
import java.io.IOException

private const val CANCEL = "Cancel"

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
        androidx.activity.result.contract.ActivityResultContracts.OpenDocument()) { uri ->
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
    if (ui.forgetNetworks) AlertDialog(
        onDismissRequest = { ui.forgetNetworks = false },
        title = { Text("Ask again about every network?") },
        text = { Text("Argus forgets which networks are yours, and asks the next time a key would be sent without HTTPS.") },
        confirmButton = { TextButton(onClick = { vm.forgetKeyNetworks(); ui.forgetNetworks = false }) { Text("Forget them") } },
        dismissButton = { TextButton(onClick = { ui.forgetNetworks = false }) { Text(CANCEL) } },
    )
    if (ui.fetchKeys) FetchKeysDialog(vm) { ui.fetchKeys = false }
    if (ui.editSnippets) SnippetsDialog(vm, cfg) { ui.editSnippets = false }
    if (ui.editTunnel) TunnelDialog(cfg.vpnTunnel, "Save", onDismiss = { ui.editTunnel = false }) { vm.update(cfg.copy(vpnTunnel = it)); ui.editTunnel = false }
    if (ui.arrangeParts) ArrangeDialog(vm) { ui.arrangeParts = false }
    if (ui.confirmReset) ResetDialog(vm) { ui.confirmReset = false }
}

private fun hostAddresses(h: Host): String = h.addresses.filter { it.address.isNotBlank() }.sortedBy { it.priority }.joinToString(" or ") { it.address }

private fun hostLine(h: Host): String = h.addresses.sortedBy { it.priority }.joinToString("  ›  ") {
    "${it.label.ifBlank { "#${it.priority}" }}: ${it.address}" + if (it.ssid.isNotBlank()) " (${it.ssid})" else ""
}

private fun serviceLine(vm: MainViewModel, cfg: Config, s: Service): String {
    val key = when {
        com.lostb053.argus.net.KeyFetcher.usable(s.apiKey) -> " · key set"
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
    item { Header("Machines", "Each machine has addresses tried in priority order. Tie an address to your home Wi-Fi name to prefer it there.") { ui.editHost = Host(newId(), "", listOf(Address("Home Wi-Fi", "", 1), Address("VPN", "", 2))) } }
    items(cfg.hosts, key = { "h" + it.id }) { h ->
        val agent = vm.agentOf(h.id)
        Row2(h.name, hostLine(h) + fromAgent(agent), mover(vm, cfg, h.orderKey), agent) { ui.editHost = h }
    }
    item { WifiNameRow(vm, onNeedWifiName) }
    item { PairAgentPanel(vm) }
    item { Header("Services", "Port, path and optional API key per service. The arrows, or dragging a card on the dashboard, change the order.") { ui.editService = Service(newId(), "", ServiceType.GENERIC, cfg.hosts.firstOrNull()?.id.orEmpty(), "http", 80) } }
    val byHost = cfg.services.sortedBy { s -> cfg.hosts.indexOfFirst { it.id == s.hostId } }
    items(byHost, key = { "s" + it.id }) { s ->
        val agent = vm.agentOf(s.id)
        Row2(s.name, serviceLine(vm, cfg, s) + fromAgent(agent), mover(vm, cfg, s.orderKey), agent) { ui.editService = s }
    }
    item {
        Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp, onClick = { ui.fetchKeys = true }) {
            Text("Fetch API keys automatically", style = MaterialTheme.typography.labelLarge, color = Tok.Primary)
            Text("Log in once and Argus reads the keys from Sonarr, Radarr, Prowlarr, SABnzbd and Jellyfin, and checks your AdGuard and Navidrome logins.",
                style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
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
        Text("To tell your Wi-Fi from others by its name, Android asks for the location permission. Argus doesn't use your location.", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
        OutlinedButton(onClick = onAsk) { Text("Allow reading Wi-Fi name") }
    }
}

private fun LazyListScope.sshRows(vm: MainViewModel, cfg: Config, ui: SettingsUi) {
    item { Header("SSH terminals", "Passwords are only stored if you tick Save.") { ui.editSsh = SshTarget(newId(), "", cfg.hosts.firstOrNull()?.id.orEmpty(), 22, "") } }
    items(cfg.ssh, key = { "t" + it.id }) { t ->
        Row2(t.name, sshLine(cfg, t), mover(vm, cfg, t.orderKey)) { ui.editSsh = t }
    }
}

private fun LazyListScope.alertAndSnippetRows(cfg: Config, ui: SettingsUi, networks: Pair<Set<String>, Set<String>>, alerts: Boolean, onAlerts: (Boolean) -> Unit) {
    item {
        Header("Alerts", "Checks every 15 minutes and notifies you when something goes down or comes back. Skipped when nothing at all is reachable (e.g. VPN off). An Argus Agent is only asked what it found. While this is off, nothing runs in the background unless you added services to this phone yourself; those are checked for their uptime history.", null)
        Panel(Modifier.fillMaxWidth().padding(vertical = 6.dp), padding = 12.dp) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Notify on down / back up", style = MaterialTheme.typography.labelLarge, modifier = Modifier.weight(1f))
                Switch(alerts, onAlerts)
            }
        }
    }
    item {
        Header("VPN", "When nothing at home answers because the VPN is off, the dashboard says so and can turn on a WireGuard tunnel.", null)
        Row2("WireGuard tunnel", cfg.vpnTunnel.ifBlank { "Not set" }) { ui.editTunnel = true }
    }
    item {
        val (mine, others) = networks
        Header("Networks for keys", "Keys of services without HTTPS are only sent in networks that you called yours, and through a VPN.", null)
        Row2(mine.joinToString { KeyRoad.nameOf(it) }.ifEmpty { "None yet" }, if (others.isEmpty()) "Argus asks when a key would be sent over a new one" else "Not yours: " + others.joinToString { KeyRoad.nameOf(it) }) { ui.forgetNetworks = true }
    }
    item {
        Header("Dashboard", "Tap a title there to fold its section. Hold it, or tap here, to change the order.", null)
        Row2("Order of the sections", cfg.parts().joinToString("  ·  ") { it.title }) { ui.arrangeParts = true }
    }
    item {
        Header("Terminal snippets", "Shown under Snippets in the terminal, to put into the line or to run at once. One command per line.") { ui.editSnippets = true }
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
                Text(if (lock.canAsk()) "Also after a minute in another app. Alerts still come." else "Set up a screen lock in Android first.", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
            }
            Switch(vm.guard.wanted, { on -> lock.ask(if (on) "To lock Argus" else "To take the lock off") { vm.setLock(on) } }, enabled = lock.canAsk() || vm.guard.wanted)
        }
    }
}

private fun LazyListScope.backupRow(ui: SettingsUi, onRestore: () -> Unit) {
    item {
        Spacer(Modifier.width(1.dp).padding(8.dp))
        HorizontalDivider()
        Column(Modifier.padding(vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("BACKUP", style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle)
            Text("Password-encrypted file with everything: machines, services, API keys, SSH logins and snippets.",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = { ui.exportAsk = true }) { Text("Export backup") }
                OutlinedButton(onClick = onRestore) { Text("Restore backup") }
            }
            TextButton(onClick = { ui.confirmReset = true }) { Text("Erase everything") }
        }
    }
}

@Composable
internal fun EditDialogs(vm: MainViewModel, cfg: Config, ui: SettingsUi, onNeedWifiName: () -> Unit) {
    ui.editHost?.let { h ->
        HostDialog(h, onDismiss = { ui.editHost = null },
            onDelete = { ui.editHost = null; if (cfg.host(h.id) != null) ui.removing = removalOf(h, vm) },
            onSave = { nh ->
                ui.save(vm, cfg.copy(hosts = cfg.hosts.upsert(nh) { it.id }), if (AgentServices.newAddress(h, nh)) cfg.services.filter { it.hostId == h.id } else emptyList())
                ui.editHost = null
                if (nh.addresses.any { it.ssid.isNotBlank() }) onNeedWifiName()
            })
    }
    ui.editService?.let { s ->
        ServiceDialog(s, cfg, onDismiss = { ui.editService = null },
            onDelete = {
                ui.editService = null
                val brings = vm.servicesFrom(s.id)
                if (cfg.services.any { it.id == s.id }) ui.removing = Removal(s.name, "Its settings and its key are removed from this phone." + if (brings > 0) " So are the $brings services that it brings." else "",
                    alone = { vm.config.value.let { c -> vm.update(c.copy(services = c.services.filter { it.id != s.id })) } })
            },
            onSave = {
                val moved = it.apiKey == s.apiKey && (it.hostId != s.hostId || it.port != s.port || it.scheme != s.scheme)
                ui.save(vm, cfg.copy(services = cfg.services.upsert(it) { x -> x.id }), if (moved) listOf(it) else emptyList())
                ui.editService = null
            })
    }
    ui.removing?.let { RemovalDialog(it) { ui.removing = null } }
    ui.moving?.let { m ->
        val keys = if (m.services.size == 1) "key" else "keys"
        AlertDialog(
            onDismissRequest = {},
            title = { Text("Send the saved $keys there?") },
            text = { Text("The address has changed. From the next look on, the $keys of ${m.services.joinToString { it.name }} would go to the new one. Is it still the same server?") },
            confirmButton = { TextButton(onClick = { ui.moving = null; m.with() }) { Text("Yes, send") } },
            dismissButton = { TextButton(onClick = { ui.moving = null; m.without() }) { Text("No, remove the $keys") } },
        )
    }
    ui.editSsh?.let { t ->
        SshDialog(t, cfg, onDismiss = { ui.editSsh = null },
            onDelete = {
                ui.editSsh = null
                if (cfg.ssh.any { it.id == t.id }) ui.removing = Removal(t.name, "Its login is removed from this phone. The server itself stays as it is, and so do keys that it knows.",
                    alone = { vm.config.value.let { c -> vm.update(c.copy(ssh = c.ssh.filter { it.id != t.id })) } })
            },
            onSave = { vm.update(cfg.copy(ssh = cfg.ssh.upsert(it) { x -> x.id })); ui.editSsh = null })
    }
}

private fun removalOf(h: Host, vm: MainViewModel): Removal {
    val (services, terminals) = vm.config.value.let { c -> c.services.filter { it.hostId == h.id } to c.ssh.filter { it.hostId == h.id } }
    fun remove(all: Boolean) = vm.config.value.let { c ->
        vm.update(c.copy(hosts = c.hosts.filter { it.id != h.id },
            services = if (all) c.services.filter { it.hostId != h.id } else c.services, ssh = if (all) c.ssh.filter { it.hostId != h.id } else c.ssh))
    }
    val names = (services.map { it.name } + terminals.map { "the terminal ${it.name}" }).joinToString()
    if (names.isEmpty()) return Removal(h.name, "Nothing here belongs to it.", { remove(false) })
    return Removal(h.name, "These belong to it: $names. Without it they can't be reached until you pick another machine for them.", { remove(false) }, { remove(true) })
}

@Composable
private fun RemovalDialog(r: Removal, onDismiss: () -> Unit) = AlertDialog(
    onDismissRequest = onDismiss,
    title = { Text("Delete ${r.name.ifBlank { "this" }}?") },
    text = { Text(r.text) },
    confirmButton = { TextButton(onClick = { onDismiss(); (r.withIt ?: r.alone)() }) { Text(if (r.withIt == null) "Delete" else "Delete all of it") } },
    dismissButton = {
        Row {
            TextButton(onClick = onDismiss) { Text(CANCEL) }
            if (r.withIt != null) TextButton(onClick = { onDismiss(); r.alone() }) { Text("Only the machine") }
        }
    },
)

/** Moves the sections of the dashboard up and down. */
@Composable
internal fun ArrangeDialog(vm: MainViewModel, onDismiss: () -> Unit) {
    val cfg by vm.view.collectAsState()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Order of the sections") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                cfg.parts().forEach { p ->
                    val mover = mover(vm, cfg, p.orderKey)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(p.title, Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge)
                        MoveButton(Icons.Filled.KeyboardArrowUp, "Move ${p.title} up", mover.up)
                        MoveButton(Icons.Filled.KeyboardArrowDown, "Move ${p.title} down", mover.down)
                    }
                }
                Text("A section only shows once there is something in it.", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle, modifier = Modifier.padding(top = 8.dp))
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
    )
}

/** Saves [next], once it is clear whether the keys of the services that [moved] may go with them. An agent proves itself, so its login may. */
private fun SettingsUi.save(vm: MainViewModel, next: Config, moved: List<Service>) {
    val keyed = moved.filter { KeyFetcher.usable(it.apiKey) && Pin.split(it.apiKey).second == null }
    if (keyed.isEmpty()) { vm.update(next); return }
    val ids = keyed.map { it.id }.toSet()
    moving = NewHome(keyed, with = { vm.update(next) }, without = { vm.update(next.copy(services = next.services.map { if (it.id in ids) it.copy(apiKey = "") else it })) })
}

private fun Context.readText(uri: Uri): String =
    contentResolver.openInputStream(uri)?.use { it.readBytes().decodeToString() } ?: throw IOException(CANT_OPEN)

private fun Context.writeText(uri: Uri, text: String) =
    contentResolver.openOutputStream(uri, "wt")?.use { it.write(text.toByteArray()) } ?: throw IOException(CANT_OPEN)

private const val CANT_OPEN = "the file can't be opened"

private fun why(e: Throwable): String = e.message ?: e.javaClass.simpleName

@Composable
private fun BackupDialogs(vm: MainViewModel, ui: SettingsUi) {
    val ctx = LocalContext.current
    val exportLauncher = androidx.activity.compose.rememberLauncherForActivityResult(
        androidx.activity.result.contract.ActivityResultContracts.CreateDocument("application/octet-stream")) { uri ->
        val text = ui.pendingExport; ui.pendingExport = null
        if (uri != null && text != null) {
            runCatching {
                ctx.writeText(uri, text)
                // Read it back to make sure the file isn't truncated.
                val back = ctx.readText(uri)
                Toast.makeText(ctx, if (back == text) "Backup saved and verified" else "Backup saved, but verification failed: try another location", Toast.LENGTH_LONG).show()
            }.onFailure { Toast.makeText(ctx, "Couldn't save: ${why(it)}", Toast.LENGTH_LONG).show() }
        }
    }
    if (ui.exportAsk) PasswordPrompt("Encrypt backup", "Choose a password of at least ${Backup.MIN_PASSWORD} characters. You'll need it to restore; it can't be recovered.", confirm = true,
        onDismiss = { ui.exportAsk = false }) { pw ->
        runCatching {
            ui.pendingExport = vm.exportBackup(pw)
            ui.exportAsk = false
            exportLauncher.launch("argus-backup-${java.time.LocalDate.now()}.argus")
        }.exceptionOrNull()?.message
    }
    ui.restoreText?.let { text ->
        PasswordPrompt("Restore backup", "This replaces your current setup.", confirm = false, onDismiss = { ui.restoreText = null }) { pw ->
            val err = vm.importBackup(text, pw)
            if (err == null) { ui.restoreText = null; Toast.makeText(ctx, "Backup restored", Toast.LENGTH_SHORT).show() }
            err
        }
    }
}

@Composable
private fun SnippetsDialog(vm: MainViewModel, cfg: Config, onDismiss: () -> Unit) {
    var text by remember { mutableStateOf(cfg.snippets.joinToString("\n")) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Terminal snippets") },
        text = {
            OutlinedTextField(text, { text = it }, modifier = Modifier.fillMaxWidth().heightIn(min = 160.dp, max = 360.dp),
                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace))
        },
        confirmButton = { TextButton(onClick = {
            vm.update(cfg.copy(snippets = text.lines().map { it.trim() }.filter { it.isNotEmpty() })); onDismiss()
        }) { Text("Save") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(CANCEL) } },
    )
}

@Composable
private fun ResetDialog(vm: MainViewModel, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Erase everything?") },
        text = { Text("Machines, services, keys and saved passwords are removed from this phone, with its SSH key, its uptime history, and the tabs and logins of its browser. Agents that can be reached forget this phone. Export a backup first if you may want your setup back.") },
        confirmButton = { TextButton(onClick = { vm.eraseSetup(); onDismiss() }) { Text("Erase") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(CANCEL) } },
    )
}

private fun <T> List<T>.upsert(item: T, id: (T) -> String): List<T> =
    if (any { id(it) == id(item) }) map { if (id(it) == id(item)) item else it } else this + item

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
private data class Mover(val up: (() -> Unit)?, val down: (() -> Unit)?)

private fun mover(vm: MainViewModel, cfg: Config, key: String): Mover {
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
private fun MoveButton(icon: ImageVector, label: String, onClick: (() -> Unit)?) {
    IconButton(onClick = { onClick?.invoke() }, enabled = onClick != null, modifier = Modifier.size(40.dp)) {
        Icon(icon, label, tint = if (onClick != null) Tok.InkSubtle else Tok.Surface3)
    }
}

internal fun agentToast(ctx: Context, name: String, agent: String) {
    Toast.makeText(ctx, "$name comes from $agent. Change it there, in the agent's window or on its page.", Toast.LENGTH_SHORT).show()
}

@Composable
private fun EditDialog(title: String, onDismiss: () -> Unit, onDelete: (() -> Unit)?, onSave: () -> Unit, content: @Composable () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(title, Modifier.weight(1f))
                if (onDelete != null) IconButton(onClick = onDelete) { Icon(Icons.Filled.Delete, "Delete") }
            }
        },
        text = { Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) { content() } },
        confirmButton = { TextButton(onClick = onSave) { Text("Save") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(CANCEL) } },
    )
}

@Composable
private fun Field(label: String, value: String, secret: Boolean = false, number: Boolean = false, onChange: (String) -> Unit) {
    OutlinedTextField(
        value, onChange, label = { Text(label) }, singleLine = true, modifier = Modifier.fillMaxWidth(),
        visualTransformation = if (secret) PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
        keyboardOptions = KeyboardOptions(keyboardType = when { number -> KeyboardType.Number; secret -> KeyboardType.Password; else -> KeyboardType.Uri }),
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun <T> Picker(label: String, options: List<T>, selected: T?, text: (T) -> String, onPick: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    ExposedDropdownMenuBox(expanded = open, onExpandedChange = { open = it }) {
        OutlinedTextField(
            value = selected?.let(text).orEmpty(), onValueChange = {}, readOnly = true, label = { Text(label) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(open) },
            modifier = Modifier.fillMaxWidth().menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable),
        )
        ExposedDropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            options.forEach { o -> DropdownMenuItem(text = { Text(text(o)) }, onClick = { onPick(o); open = false }) }
        }
    }
}

/** The [name] somebody typed, or else what tells it apart best, so that nothing is left without one. */
internal fun named(name: String, instead: String?, kind: String): String = name.trim().ifEmpty { instead?.ifBlank { null } ?: kind }

@Composable
private fun HostDialog(h: Host, onDismiss: () -> Unit, onDelete: () -> Unit, onSave: (Host) -> Unit) {
    var name by remember { mutableStateOf(h.name) }
    val addrs = remember { h.addresses.toMutableStateList() }
    EditDialog("Machine", onDismiss, onDelete, onSave = {
        val known = addrs.filter { it.address.isNotBlank() }
        onSave(h.copy(name = named(name, known.firstOrNull()?.address, "Machine"), addresses = known))
    }) {
        Field("Name", name) { name = it }
        addrs.forEachIndexed { i, a ->
            Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Address ${i + 1}", Modifier.weight(1f), fontWeight = FontWeight.SemiBold)
                        IconButton(onClick = { addrs.removeAt(i) }) { Icon(Icons.Filled.Delete, "Remove") }
                    }
                    Field("Label (e.g. Home Wi-Fi, VPN)", a.label) { addrs[i] = a.copy(label = it) }
                    Field("IP or hostname", a.address) { addrs[i] = a.copy(address = it.trim()) }
                    Field("Priority (1 = first)", a.priority.toString(), number = true) { addrs[i] = a.copy(priority = it.filter(Char::isDigit).toIntOrNull() ?: 1) }
                    Field("Only on Wi-Fi named (optional)", a.ssid) { addrs[i] = a.copy(ssid = it) }
                }
            }
        }
        TextButton(onClick = { addrs.add(Address("", "", (addrs.maxOfOrNull { it.priority } ?: 0) + 1)) }) { Text("+ Add address") }
    }
}

@Composable
private fun ServiceDialog(s: Service, cfg: Config, onDismiss: () -> Unit, onDelete: () -> Unit, onSave: (Service) -> Unit) {
    var name by remember { mutableStateOf(s.name) }
    var type by remember { mutableStateOf(s.type) }
    var hostId by remember { mutableStateOf(s.hostId) }
    var scheme by remember { mutableStateOf(s.scheme) }
    var port by remember { mutableStateOf(s.port.toString()) }
    var path by remember { mutableStateOf(s.path) }
    var key by remember { mutableStateOf(s.apiKey) }
    var anyAnswer by remember { mutableStateOf(s.anyAnswer) }
    EditDialog("Service", onDismiss, onDelete, onSave = {
        onSave(s.copy(name = named(name, if (type == ServiceType.GENERIC) null else type.label, "Service"), type = type, hostId = hostId, scheme = scheme, port = port.toIntOrNull() ?: 80, path = path.trim(), apiKey = key.trim(), anyAnswer = anyAnswer))
    }) {
        Field("Name", name) { name = it }
        Picker("Type", ServiceType.entries, type, { it.label }) { type = it }
        Picker("Machine", cfg.hosts, cfg.host(hostId), { it.name }) { hostId = it.id }
        Picker("Scheme", listOf("http", "https"), scheme, { it }) { scheme = it }
        Field("Port", port, number = true) { port = it.filter(Char::isDigit) }
        Field("Base path (optional, e.g. /sonarr)", path) { path = it }
        if (type == ServiceType.AGENT) Field("Its login (scan the pairing code to get one)", key, secret = true) { key = it }
        else if (type.keyHint.isNotEmpty()) Field(type.keyHint + " (optional, for extra info)", key, secret = true) { key = it }
        if (scheme == "http" && key.isNotBlank() && Pin.split(key).second == null) {
            Text("Without HTTPS this travels unencrypted. Argus sends it only in your own network or through a VPN.", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Count server errors, such as 502, as up", Modifier.weight(1f))
            Switch(anyAnswer, { anyAnswer = it })
        }
    }
}

@Composable
private fun SshDialog(t: SshTarget, cfg: Config, onDismiss: () -> Unit, onDelete: () -> Unit, onSave: (SshTarget) -> Unit) {
    var name by remember { mutableStateOf(t.name) }
    var hostId by remember { mutableStateOf(t.hostId) }
    var port by remember { mutableStateOf(t.port.toString()) }
    var user by remember { mutableStateOf(t.username) }
    var pw by remember { mutableStateOf(t.password) }
    var save by remember { mutableStateOf(t.savePassword) }
    var key by remember { mutableStateOf(t.privateKey) }
    var hostKey by remember { mutableStateOf(t.hostKey) }
    EditDialog("SSH terminal", onDismiss, onDelete, onSave = {
        // Pointing the terminal at another host or port invalidates the pinned key.
        val moved = hostId != t.hostId || (port.toIntOrNull() ?: 22) != t.port
        onSave(t.copy(name = named(name, cfg.host(hostId)?.name, "Terminal"), hostId = hostId, port = port.toIntOrNull() ?: 22, username = user.trim(),
            password = if (save) pw else "", savePassword = save, privateKey = key.trim(), hostKey = if (moved) "" else hostKey))
    }) {
        Field("Name", name) { name = it }
        Picker("Machine", cfg.hosts, cfg.host(hostId), { it.name }) { hostId = it.id }
        Field("Port", port, number = true) { port = it.filter(Char::isDigit) }
        Field("Username", user) { user = it }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Save password", Modifier.weight(1f))
            Switch(save, { save = it })
        }
        if (save) Field("Password / key passphrase", pw, secret = true) { pw = it }
        OutlinedTextField(
            key, { key = it }, label = { Text("Private key (optional, PEM/OpenSSH)") },
            modifier = Modifier.fillMaxWidth().heightIn(min = 80.dp, max = 160.dp),
            textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
        )
        // Without a passphrase there is nothing to ask for, so the terminal opens straight away.
        KeyFileButton { key = it.text; if (!it.encrypted) { pw = ""; save = true } }
        Text("Host key", style = MaterialTheme.typography.labelMedium, color = Tok.InkSubtle)
        if (hostKey.isBlank()) {
            Text("Not known yet. The terminal shows it before it connects for the first time and asks whether it is the right one. A different key is refused from then on.",
                style = MaterialTheme.typography.bodySmall, color = Tok.InkTertiary)
        } else {
            Text(com.lostb053.argus.ssh.fingerprint(hostKey), style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace), color = Tok.InkMuted)
            TextButton(onClick = { hostKey = "" }) { Text("Forget host key") }
        }
    }
}

@Composable
private fun PasswordPrompt(title: String, hint: String, confirm: Boolean, onDismiss: () -> Unit, onOk: (String) -> String?) {
    var pw by remember { mutableStateOf("") }
    var pw2 by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(hint, style = MaterialTheme.typography.bodySmall)
                Field("Password", pw, secret = true) { pw = it; error = null }
                if (confirm) Field("Repeat password", pw2, secret = true) { pw2 = it; error = null }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = { TextButton(onClick = {
            error = if (confirm && pw != pw2) "Passwords don't match" else onOk(pw)
        }) { Text("OK") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(CANCEL) } },
    )
}

@Composable
private fun FetchKeysDialog(vm: MainViewModel, onDismiss: () -> Unit) {
    var user by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    val known = vm.config.collectAsState().value.let { c -> c.services.filter { it.type in KeyFetcher.supported }.map { it to c.host(it.hostId) } }
    val picked = remember { known.filter { (s, _) -> !KeyFetcher.usable(s.apiKey) }.map { it.first.id }.toMutableStateList() }
    var running by remember { mutableStateOf(false) }
    var results by remember { mutableStateOf<List<com.lostb053.argus.net.KeyFetcher.Result>?>(null) }
    AlertDialog(
        onDismissRequest = { if (!running) onDismiss() },
        title = { Text("Fetch API keys") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val r = results
                if (r == null) {
                    Text("Use the login you use for these apps' web pages. Apps that don't ask for a login on your network work with it left blank. The login is only kept for AdGuard and Navidrome, where it is their key. It is sent to the services you tick, so check that their addresses are yours.",
                        style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
                    Field("Username", user) { user = it }
                    Field("Password", pass, secret = true) { pass = it }
                    if (known.isEmpty()) Text("None of the services on this phone has a key to read.")
                    known.forEach { (s, h) ->
                        val on = s.id in picked
                        Row(Modifier.fillMaxWidth().toggleable(on, enabled = !running, role = Role.Checkbox) { if (it) picked += s.id else picked -= s.id }, verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(on, null, Modifier.padding(8.dp))
                            Column {
                                Text(s.name, style = MaterialTheme.typography.bodyMedium)
                                Text("${s.scheme}://${h?.let(::hostAddresses) ?: "?"}:${s.port}" + if (KeyFetcher.usable(s.apiKey)) ", has a key" else "", style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
                            }
                        }
                    }
                    if (running) Text("Working…", color = Tok.Sky)
                } else {
                    r.forEach { res ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(if (res.key != null) "✓" else "✕", color = if (res.key != null) Online else Offline, modifier = Modifier.width(22.dp))
                            Text(res.service.name, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                            Text(res.message, style = MaterialTheme.typography.bodySmall, color = Tok.InkSubtle)
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (results == null) TextButton(enabled = !running && picked.isNotEmpty(), onClick = {
                running = true
                vm.fetchKeys(user, pass, picked.toSet()) { results = it; running = false }
            }) { Text("Fetch") }
            else TextButton(onClick = onDismiss) { Text("Done") }
        },
        dismissButton = { if (results == null) TextButton(enabled = !running, onClick = onDismiss) { Text(CANCEL) } },
    )
}
