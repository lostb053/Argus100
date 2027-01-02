package com.lostb053.argus.ui.settings

import android.content.Context
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.parts
import com.lostb053.argus.net.Updates
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.LineIcons
import com.lostb053.argus.ui.overview.many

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
    var removing by mutableStateOf<Removal?>(null)
    var moving by mutableStateOf<NewHome?>(null)
}

/** The settings: a list of what there is, and a page for each. [path] says which pages are open, see [Pages]. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(vm: MainViewModel, path: String, onPath: (String) -> Unit, onNeedWifiName: () -> Unit, onNeedNotifications: () -> Unit) {
    val cfg by vm.config.collectAsState()
    val view by vm.view.collectAsState()
    val ui = remember { SettingsUi() }
    val page = Pages.of(path).lastOrNull()
    val back = { onPath(Pages.back(path)) }
    val open: (Page) -> Unit = { onPath(Pages.open(path, it)) }
    BackHandler(enabled = page != null, onBack = back)
    // What a page was about can be deleted from it, or be gone from the agent.
    val gone = page != null && !view.has(page)
    LaunchedEffect(gone, path) { if (gone) back() }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(page?.let { titleOf(it, view) } ?: "Settings", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = { if (page != null) IconButton(onClick = back) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") } },
                actions = { page?.let { Actions(it.topic, open, back) } },
            )
        },
    ) { pad ->
        val whole = Modifier.padding(pad).fillMaxSize().padding(horizontal = 12.dp)
        // Keeps how far each page was scrolled, for the way back.
        rememberSaveableStateHolder().SaveableStateProvider(path) {
            when (page?.topic) {
                Topic.ARRANGE_MACHINES -> ArrangeList(vm, ::machinesOf, whole)
                Topic.ARRANGE_SERVICES -> ArrangeList(vm, ::servicesOf, whole)
                Topic.OVERVIEW -> Column(whole) {
                    Hint("Drag to change the order. Tap a title on the overview to fold that section. One without anything in it isn't shown.")
                    ArrangeList(vm, ::partsOf)
                }
                else -> Column(whole.verticalScroll(rememberScrollState()).padding(bottom = 16.dp)) {
                    if (page == null) {
                        FirstPage(vm, view, open, onNeedNotifications)
                    } else if (!gone) {
                        PageContent(vm, view, page, ui, open, onNeedWifiName, onNeedNotifications)
                    }
                }
            }
        }
    }

    EditDialogs(vm, cfg, ui, onNeedWifiName)
    BackupDialogs(vm, ui)
    PageDialogs(vm, cfg, ui)
}

private const val ARRANGE = "Arrange"

/** What a page has at the top besides its title. */
@Composable
private fun Actions(topic: Topic, open: (Page) -> Unit, back: () -> Unit) {
    when (topic) {
        Topic.MACHINES -> TextButton(onClick = { open(Page(Topic.ARRANGE_MACHINES)) }) { Text(ARRANGE) }
        Topic.SERVICES -> TextButton(onClick = { open(Page(Topic.ARRANGE_SERVICES)) }) { Text(ARRANGE) }
        Topic.ARRANGE_MACHINES, Topic.ARRANGE_SERVICES -> TextButton(onClick = back) { Text("Done") }
        else -> {}
    }
}

/** Whether what [page] shows is still there. */
private fun Config.has(page: Page): Boolean = when (page.topic) {
    Topic.MACHINE -> host(page.id) != null
    Topic.AGENT, Topic.SERVICE -> services.any { it.id == page.id }
    else -> true
}

private fun titleOf(page: Page, cfg: Config): String = when (page.topic) {
    Topic.MACHINE -> cfg.host(page.id)?.name
    Topic.AGENT, Topic.SERVICE -> cfg.services.firstOrNull { it.id == page.id }?.name
    else -> null
}?.ifBlank { null } ?: page.topic.title

@Composable
private fun PageContent(
    vm: MainViewModel,
    cfg: Config,
    page: Page,
    ui: SettingsUi,
    open: (Page) -> Unit,
    onNeedWifiName: () -> Unit,
    onNeedNotifications: () -> Unit,
) {
    when (page.topic) {
        Topic.AGENT, Topic.SERVICE, Topic.MACHINE -> ThingPage(vm, cfg, page, ui, open)
        Topic.CONNECT -> ConnectPage(vm)
        Topic.MACHINES -> MachinesPage(vm, cfg, ui, onNeedWifiName, open)
        Topic.SERVICES -> ServicesPage(vm, cfg, ui, open)
        Topic.SNIPPETS -> SnippetsPage(cfg, ui)
        Topic.ALERTS -> AlertsPage(vm, onNeedNotifications)
        Topic.NETWORK -> NetworkPage(vm, cfg, ui, onNeedWifiName)
        Topic.BACKUP -> BackupPage(ui)
        Topic.ABOUT -> AboutPage(vm, onNeedNotifications)
        Topic.ARRANGE_MACHINES, Topic.ARRANGE_SERVICES, Topic.OVERVIEW -> {} // these scroll by themselves
    }
}

/** The page of one machine, service or agent. */
@Composable
private fun ThingPage(vm: MainViewModel, cfg: Config, page: Page, ui: SettingsUi, open: (Page) -> Unit) {
    if (page.topic == Topic.MACHINE) {
        cfg.host(page.id)?.let { MachinePage(vm, cfg, it, ui, open) }
        return
    }
    val service = cfg.services.firstOrNull { it.id == page.id } ?: return
    if (page.topic == Topic.AGENT) AgentPage(vm, cfg, service, ui, open) else ServicePage(vm, cfg, service)
}

/** Everything there is to set, each with how it is set. */
@Composable
private fun FirstPage(vm: MainViewModel, cfg: Config, open: (Page) -> Unit, onNeedNotifications: () -> Unit) {
    val networks by vm.networks.collectAsState()

    @Composable
    fun Entry(topic: Topic, sub: String, icon: ImageVector) = Line(topic.title, sub, icon, leads = true, subLines = 1) { open(Page(topic)) }

    AgentLines(vm, cfg, open)
    Group {
        Entry(Topic.MACHINES, cfg.hosts.joinToString { it.name }.ifEmpty { "None yet. Terminals are here too" }, LineIcons.Machine)
        Rule()
        Entry(Topic.SERVICES, servicesLine(cfg, vm::agentOf), LineIcons.Services)
        Rule()
        Entry(Topic.SNIPPETS, many(cfg.snippets.size, "command"), LineIcons.Snippets)
    }
    Group {
        AlertSwitch(vm, onNeedNotifications, LineIcons.Bell) { open(Page(Topic.ALERTS)) }
        Rule()
        LockSwitch(vm)
        Rule()
        Entry(Topic.NETWORK, networkLine(cfg.vpnTunnel, networks.first), LineIcons.Network)
        Rule()
        Entry(Topic.OVERVIEW, cfg.parts().joinToString { it.title }, LineIcons.Order)
    }
    Group {
        Entry(Topic.BACKUP, "", LineIcons.Backup)
        Rule()
        val ctx = LocalContext.current
        Entry(Topic.ABOUT, "Version " + remember { Updates.installedVersion(ctx) }, LineIcons.Info)
    }
}

internal fun hostAddresses(h: Host): String = h.addresses.filter { it.address.isNotBlank() }.sortedBy { it.priority }.joinToString(" or ") { it.address }

internal fun agentToast(ctx: Context, name: String, agent: String) {
    Toast.makeText(ctx, "$name comes from $agent. Change it there, in the agent's window or on its page.", Toast.LENGTH_SHORT).show()
}
