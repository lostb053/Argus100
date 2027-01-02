package com.lostb053.argus.ui.settings

import android.Manifest
import android.content.pm.PackageManager
import androidx.compose.foundation.layout.Column
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.newId
import com.lostb053.argus.net.agent.Pin
import com.lostb053.argus.net.services.KeyFetcher
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.FeatherIcon
import com.lostb053.argus.ui.common.LineIcons
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.many

internal const val UNNAMED = "(unnamed)"
private const val NO_MACHINE = "Without a machine"

internal fun newHost() = Host(newId(), "", listOf(Address("Home Wi-Fi", "", 1), Address("VPN", "", 2)))

private fun agentsOf(cfg: Config) = cfg.services.filter { it.type == ServiceType.AGENT }

/** The services other than the agents, under the names of their machines and in the order of those. */
internal fun servicesByMachine(cfg: Config): List<Pair<String, List<Service>>> {
    val services = cfg.services.filter { it.type != ServiceType.AGENT }
    val known = cfg.hosts.map { h -> h.name.ifBlank { UNNAMED } to services.filter { it.hostId == h.id } }
    return (known + (NO_MACHINE to services.filter { cfg.host(it.hostId) == null })).filter { it.second.isNotEmpty() }
}

/** How many services there are and where they come from, such as "17, all from Argus Agent". */
internal fun servicesLine(cfg: Config, agentOf: (String) -> String?): String {
    val services = cfg.services.filter { it.type != ServiceType.AGENT }
    val from = services.mapNotNull { agentOf(it.id) }
    val who = from.distinct().singleOrNull() ?: "agents"
    return when {
        services.isEmpty() -> "None yet"
        from.isEmpty() -> "${services.size}"
        from.size == services.size -> "${services.size}, all from $who"
        else -> "${services.size}, ${from.size} of them from $who"
    }
}

/** An agent that was paired before its connection was encrypted. */
internal fun needsNewCode(s: Service) = s.type == ServiceType.AGENT && s.apiKey.isNotBlank() && s.scheme == "http" && Pin.split(s.apiKey).second == null

internal fun agentLine(st: ServiceStatus?, brings: Int): String = when {
    st == null -> "Not looked at yet"
    !st.online -> "Can't be reached right now"
    brings > 0 -> "Connected, brings ${many(brings, "service")}"
    else -> "Connected"
}

/** The agents on the first page, or the way to connect one. */
@Composable
internal fun AgentLines(vm: MainViewModel, cfg: Config, open: (Page) -> Unit) {
    val status by vm.status.collectAsState()
    val agents = agentsOf(cfg)
    Group {
        agents.forEachIndexed { i, a ->
            if (i > 0) Rule()
            val old = needsNewCode(a)
            Line(
                a.name.ifBlank { UNNAMED },
                if (old) "Needs a new code to encrypt the connection" else agentLine(status[a.id], vm.servicesFrom(a.id)),
                FeatherIcon,
                subColor = if (old) Tok.Warning else Tok.InkSubtle,
                leads = true,
            ) { open(Page(Topic.AGENT, a.id)) }
        }
        if (agents.isEmpty()) {
            Line("Connect an Argus Agent", "Optional. It brings your services and how your machines are", FeatherIcon, leads = true) {
                open(Page(Topic.CONNECT))
            }
        }
    }
}

@Composable
internal fun AgentPage(vm: MainViewModel, cfg: Config, a: Service, ui: SettingsUi, open: (Page) -> Unit) {
    val status by vm.status.collectAsState()
    val st = status[a.id]
    val brings = vm.servicesFrom(a.id)
    Group {
        Line(
            agentLine(st, 0),
            listOfNotNull(cfg.host(a.hostId)?.name, "${a.scheme}:${a.port}").joinToString(", "),
            FeatherIcon,
            color = if (st?.online == true) Tok.Success else Tok.Ink,
        )
    }
    if (needsNewCode(a)) {
        Hint(
            "It was paired before version 1.7, so the connection isn't encrypted and the login is the same for all phones. Update the agent and scan a new code.",
            Tok.Warning,
        )
    }
    Group {
        Line("Services", "Brings $brings", LineIcons.Services, leads = true) { open(Page(Topic.SERVICES)) }
        Rule()
        Line("Address and login", icon = Icons.Filled.Settings) { ui.editService = a }
        Rule()
        Line("Pair again", "Scan or paste a new code", LineIcons.Scan, leads = true) { open(Page(Topic.CONNECT)) }
    }
    Group { Line("Connect another agent", icon = Icons.Filled.Add, color = Tok.Primary, leads = true) { open(Page(Topic.CONNECT)) } }
    Group {
        Line("Remove this agent", if (brings > 0) "Its ${many(brings, "service")} go with it" else "", color = Tok.Danger) { ui.removing = removalOf(a, vm) }
    }
}

@Composable
internal fun MachinesPage(vm: MainViewModel, cfg: Config, ui: SettingsUi, onNeedWifiName: () -> Unit, open: (Page) -> Unit) {
    Group {
        cfg.hosts.forEachIndexed { i, h ->
            if (i > 0) Rule()
            val terminals = cfg.ssh.count { it.hostId == h.id }
            val line = listOfNotNull(
                h.addresses.sortedBy { it.priority }.joinToString(", then ") { it.address }.ifEmpty { null },
                if (terminals == 0) {
                    null
                } else if (terminals == 1) {
                    "terminal"
                } else {
                    "$terminals terminals"
                },
            )
            Line(h.name.ifBlank { UNNAMED }, line.joinToString("  ·  "), LineIcons.Machine, leads = true) { open(Page(Topic.MACHINE, h.id)) }
        }
        if (cfg.hosts.isNotEmpty()) Rule()
        Line("Add a machine", icon = Icons.Filled.Add, color = Tok.Primary) { ui.editHost = newHost() }
    }
    Hint("Argus tries the addresses of a machine in this order.")
    val lost = cfg.ssh.filter { cfg.host(it.hostId) == null }
    if (lost.isNotEmpty()) {
        Title("Terminals without a machine")
        Group { lost.forEachIndexed { i, t -> TerminalLine(t, i > 0) { ui.editSsh = t } } }
    }
    WifiNameRow(vm, onNeedWifiName)
}

@Composable
private fun TerminalLine(t: SshTarget, rule: Boolean, onClick: () -> Unit) {
    if (rule) Rule()
    val login = when {
        t.privateKey.isNotBlank() -> "Logs in with a key"
        t.savePassword && t.password.isNotEmpty() -> "Password saved"
        else -> "Asks for the password"
    }
    Line(t.name.ifBlank { UNNAMED }, "${t.username}, port ${t.port}  ·  $login", LineIcons.Terminal, onClick = onClick)
}

/** One machine with all that belongs to it. What comes from an agent is changed there. */
@Composable
internal fun MachinePage(vm: MainViewModel, cfg: Config, h: Host, ui: SettingsUi, open: (Page) -> Unit) {
    val agent = vm.agentOf(h.id)
    val edit: (() -> Unit)? = if (agent == null) ({ ui.editHost = h }) else null
    if (agent != null) Hint(changedOn(agent))
    Title("Addresses, tried from the top")
    Group {
        h.addresses.sortedBy { it.priority }.forEachIndexed { i, a ->
            if (i > 0) Rule()
            Line(a.label.ifBlank { "Address ${i + 1}" }, if (a.ssid.isBlank()) "" else "Only on the Wi-Fi ${a.ssid}", value = a.address, onClick = edit)
        }
        if (edit != null) {
            if (h.addresses.isNotEmpty()) Rule()
            Line("Change name and addresses", color = Tok.Primary, onClick = edit)
        }
    }
    val terminals = cfg.ssh.filter { it.hostId == h.id }
    Title(if (terminals.size > 1) "Terminals" else "Terminal")
    Group {
        terminals.forEachIndexed { i, t -> TerminalLine(t, i > 0) { ui.editSsh = t } }
        if (terminals.isNotEmpty()) Rule()
        Line("Add a terminal", icon = Icons.Filled.Add, color = Tok.Primary) { ui.editSsh = SshTarget(newId(), "", h.id, 22, "") }
    }
    val services = cfg.services.filter { it.hostId == h.id && it.type != ServiceType.AGENT }
    if (services.isNotEmpty()) {
        Title("Services")
        ServiceGroup(vm, services, ui, open)
    }
    if (edit != null) Group { Line("Delete this machine", color = Tok.Danger) { ui.removing = removalOf(h, vm) } }
}

private fun changedOn(agent: String) = "From $agent. Change it there, in the agent's window or on its page."

@Composable
private fun ServiceGroup(vm: MainViewModel, services: List<Service>, ui: SettingsUi, open: (Page) -> Unit) = Group {
    services.forEachIndexed { i, s ->
        if (i > 0) Rule()
        val bad = s.apiKey.isNotBlank() && !KeyFetcher.usable(s.apiKey)
        Line(s.name.ifBlank { UNNAMED }, if (bad) "Its key isn't valid" else "", value = ":${s.port}${s.path}", subColor = Tok.Warning) {
            if (vm.agentOf(s.id) == null) ui.editService = s else open(Page(Topic.SERVICE, s.id))
        }
    }
}

@Composable
internal fun ServicesPage(vm: MainViewModel, cfg: Config, ui: SettingsUi, open: (Page) -> Unit) {
    val (theirs, mine) = cfg.services.filter { it.type != ServiceType.AGENT }.partition { vm.agentOf(it.id) != null }
    theirs.mapNotNull { vm.agentOf(it.id) }.distinct().forEach { agent ->
        Hint(if (mine.isEmpty()) "From $agent. Change them there, in the agent's window or on its page." else "Those from $agent are changed there.")
    }
    servicesByMachine(cfg).forEach { (machine, services) ->
        Title(machine)
        ServiceGroup(vm, services, ui, open)
    }
    Group {
        Line(if (theirs.isEmpty()) "Add a service" else "Add one to this phone only", icon = Icons.Filled.Add, color = Tok.Primary) {
            ui.editService = Service(newId(), "", ServiceType.GENERIC, cfg.hosts.firstOrNull()?.id.orEmpty(), "http", 80)
        }
        // It can only read the keys of what is set up here.
        if (mine.any { it.type in KeyFetcher.supported && !KeyFetcher.usable(it.apiKey) }) {
            Rule()
            Line("Fetch missing API keys", "Log in once, and Argus reads them from your services", color = Tok.Primary) { ui.fetchKeys = true }
        }
    }
}

/** A service that an agent brings. Those of this phone open their edit window instead. */
@Composable
internal fun ServicePage(vm: MainViewModel, cfg: Config, s: Service) {
    Group {
        Line("Kind", value = s.type.label)
        Rule()
        Line("Machine", value = cfg.host(s.hostId)?.name ?: "?")
        Rule()
        Line("Address", value = "${s.scheme}:${s.port}${s.path}")
        if (s.type.keyHint.isNotEmpty()) {
            Rule()
            Line("Key", value = if (KeyFetcher.usable(s.apiKey)) "shared by the agent" else "not shared")
        }
    }
    vm.agentOf(s.id)?.let { Hint(changedOn(it)) }
}

/** Asks for the permission to read the name of the Wi-Fi, as long as it is missing. */
@Composable
internal fun WifiNameRow(vm: MainViewModel, onAsk: () -> Unit) {
    val ctx = LocalContext.current
    val network by vm.network.collectAsState() // it is looked at again once the question was answered
    val may = remember(network) { ContextCompat.checkSelfPermission(ctx, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED }
    if (may) return
    Column {
        Hint("To tell your Wi-Fi from others by its name, Android asks for the location permission. Argus doesn't use your location.")
        OutlinedButton(onClick = onAsk) { Text("Allow reading Wi-Fi name") }
    }
}
