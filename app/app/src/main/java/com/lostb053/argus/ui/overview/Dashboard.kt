package com.lostb053.argus.ui.overview

import android.content.Context
import android.content.Intent
import android.os.Build
import android.view.HapticFeedbackConstants
import android.view.View
import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridItemScope
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Menu
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.History
import com.lostb053.argus.data.Part
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.orderKey
import com.lostb053.argus.data.parts
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.Check
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.HostHealth
import com.lostb053.argus.net.agent.ServiceAction
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.net.services.Actions
import com.lostb053.argus.net.services.NowData
import com.lostb053.argus.net.services.NowItem
import com.lostb053.argus.net.services.QuickAction
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.Arrangeable
import com.lostb053.argus.ui.common.Badge
import com.lostb053.argus.ui.common.LocalLock
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.common.Unknown
import com.lostb053.argus.ui.common.rememberArranging
import com.lostb053.argus.ui.services.CheckSheet
import com.lostb053.argus.ui.services.ControlPart
import com.lostb053.argus.ui.services.LogSheet
import com.lostb053.argus.ui.services.PausePart
import com.lostb053.argus.ui.services.checkSection
import com.lostb053.argus.ui.services.customSection
import com.lostb053.argus.ui.services.runnables
import com.lostb053.argus.ui.settings.ArrangeDialog
import com.lostb053.argus.ui.settings.EditDialogs
import com.lostb053.argus.ui.settings.SettingsUi
import com.lostb053.argus.ui.settings.agentToast
import com.lostb053.argus.ui.settings.named
import kotlinx.coroutines.launch

/** Shown until there is a service or a terminal. */
@Composable
private fun GettingStarted(onSettings: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 32.dp)) {
        Text("Nothing to watch yet", style = MaterialTheme.typography.headlineSmall)
        Spacer(Modifier.height(8.dp))
        Text(
            "With an Argus Agent on your server or PC, scan its pairing code: its services and terminals are added for you. Or add machines and services yourself, or restore a backup.",
            style = MaterialTheme.typography.bodyMedium,
            color = Tok.InkSubtle,
        )
        Spacer(Modifier.height(16.dp))
        Button(onClick = onSettings) { Text("Open Settings") }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DashboardScreen(vm: MainViewModel, openDrawer: () -> Unit, onOpenInTab: (String) -> Unit, onTerminals: () -> Unit, onSettings: () -> Unit) {
    val cfg by vm.view.collectAsState()
    val status by vm.status.collectAsState()
    val sshUp by vm.sshReachable.collectAsState()
    val refreshing by vm.refreshing.collectAsState()
    val network by vm.network.collectAsState()
    val now by vm.now.collectAsState()
    val uptime by vm.uptime.collectAsState()
    val reports by vm.reports.collectAsState()
    val away by vm.away.collectAsState()
    val lock = LocalLock.current
    val asked by vm.asksNetwork.collectAsState()
    val fixing = rememberFixState(vm)
    val rewind by vm.rewind.collectAsState()
    val scope = rememberCoroutineScope()
    val look = rememberLookBack(rewind)
    val ctx = LocalContext.current
    var sheetFor by remember { mutableStateOf<Service?>(null) }
    var eyeFor by remember { mutableStateOf<Eye?>(null) }
    val eyes = remember(cfg, status, reports) { Eyes.all(cfg, status, reports.values.map { it.eyes }) }
    val hosts = remember(cfg, reports) { agentHosts(cfg, reports) }
    val checks = remember(reports) { reports.values.flatMap { it.checks }.distinctBy { it.key } }
    val runs by vm.runs.collectAsState()
    val custom = remember(reports, runs) { runnables(reports, runs) }
    val view = LocalView.current
    val own by vm.config.collectAsState()
    val edit = remember { SettingsUi() }
    val arrange = rememberArranging { key, target -> vm.move(key, target) }
    // Hold a card and let go: its edit window. Hold and move: drag it.
    var arrangeParts by remember { mutableStateOf(false) }

    @Composable
    fun Title(text: String, count: String?, key: String) = SectionTitle(text, count, key in cfg.folded, onHold = { arrangeParts = true }) { vm.fold(key) }

    Scaffold(
        containerColor = Tok.Canvas,
        topBar = {
            DashboardBar(openDrawer, onRefresh = vm::refreshNow) {
                BarBadges(cfg, status, away, network)
            }
        },
    ) { pad ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = vm::refreshNow, modifier = Modifier.padding(pad).fillMaxSize()) {
            LazyVerticalGrid(
                columns = GridCells.Adaptive(150.dp),
                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                state = arrange.grid,
                modifier = with(arrange) { Modifier.fillMaxSize().watchFinger() },
            ) {
                networkSection(asked, vm::answerNetwork)
                if (eyes.isNotEmpty()) {
                    wide("overview") {
                        Overview(eyes, away, fixing, vm, look) { e ->
                            sheetFor = serviceOf(e, cfg)
                            eyeFor = e.takeIf { it.kind != Eye.SERVICE }
                        }
                    }
                    happeningsSection(look) { scope.launch { arrange.grid.animateScrollToItem(0) } }
                }
                cfg.parts().forEach { part ->
                    val folded = part.orderKey in cfg.folded
                    val title: @Composable (String?) -> Unit = { count -> Title(part.title, count, part.orderKey) }
                    when (part) {
                        Part.NOW -> nowSection(now, folded, title) { id -> sheetFor = cfg.services.firstOrNull { it.id == id } }
                        Part.SERVICES -> serviceSections(cfg, status, { text, count, key -> Title(text, count, key) }) { s ->
                            Arrangeable(arrange, s.orderKey, onHold = { edit.open(s, vm, ctx) }) { drag ->
                                ServiceCard(s.name, s.type.label, status[s.id], uptime[s.id], drag) { sheetFor = s }
                            }
                        }
                        Part.TERMINALS -> terminalSection(cfg.ssh, folded, title) { t ->
                            Arrangeable(arrange, t.orderKey, onHold = { edit.editSsh = t }) { drag ->
                                SshCard(t, sshUp[t.id].takeUnless { away != null }, drag) {
                                    lock.ask("To open ${t.name}") {
                                        vm.guard.enterShell()
                                        vm.openTerminal(t)
                                        onTerminals()
                                    }
                                }
                            }
                        }
                        Part.MACHINES -> healthSection(hosts, folded, title)
                        Part.CHECKS -> checkSection(checks, folded, title) { c -> eyeFor = eyes.firstOrNull { it.key == c.key } }
                        Part.FIXES -> customSection(custom, folded, title) { r ->
                            lock.ask("To run ${r.fix.name}") { vm.run(r.agent, r.fix) { well -> view.feel(well) } }
                        }
                    }
                }
                hints(cfg, now, onSettings)
            }
        }
    }

    EditDialogs(vm, own, edit) {}
    if (arrangeParts) ArrangeDialog(vm) { arrangeParts = false }
    Picked(vm, sheetFor, eyeFor, eyes, fixing, onOpenInTab) {
        sheetFor = null
        eyeFor = null
    }
}

private fun LazyGridScope.networkSection(asked: String?, onAnswer: (String, Boolean) -> Unit) {
    if (asked != null) wide("network") { WhoseNetwork(asked) { mine -> onAnswer(asked, mine) } }
}

/** All about the service or the feather that was tapped. */
@Composable
private fun Picked(vm: MainViewModel, service: Service?, eye: Eye?, eyes: List<Eye>, fixing: FixState, onOpenInTab: (String) -> Unit, onDismiss: () -> Unit) {
    val open = { url: String ->
        onDismiss()
        onOpenInTab(url)
    }
    service?.let { PickedService(vm, it, eyes, fixing, onDismiss, open) }
    eye?.let { AboutEye(vm, asItIs(it, eyes), fixing, onDismiss, open) }
}

/** Edits [s], unless it comes from an agent and is edited there. */
private fun SettingsUi.open(s: Service, vm: MainViewModel, ctx: Context) {
    val agent = vm.agentOf(s.id)
    if (agent == null) editService = s else agentToast(ctx, s.name, agent)
}

/** Opens [url] outside of Argus. */
private fun Context.openOutside(url: String) = startActivity(Intent(Intent.ACTION_VIEW, url.toUri()))

@Composable
private fun PickedService(vm: MainViewModel, s: Service, eyes: List<Eye>, fixing: FixState, onDismiss: () -> Unit, onOpen: (String) -> Unit) {
    val cfg by vm.view.collectAsState()
    val status by vm.status.collectAsState()
    val uptime by vm.uptime.collectAsState()
    val ctx = LocalContext.current
    ServiceSheet(
        s,
        status[s.id],
        uptime[s.id],
        mend = { FixService(s, eyes, fixing) },
        runs = {
            HowItRuns(vm, s, fixing)
            PausePart(vm, s, cfg.host(s.hostId)?.name)
        },
        onDismiss = onDismiss,
        onOpen = onOpen,
        onOpenExternal = ctx::openOutside,
        onAction = { a -> vm.runAction(s, a) { msg -> Toast.makeText(ctx, "${s.name}: $msg", Toast.LENGTH_SHORT).show() } },
    )
}

/** What is known about something that isn't a service. */
@Composable
private fun AboutEye(vm: MainViewModel, e: Eye, fixing: FixState, onDismiss: () -> Unit, onOpen: (String) -> Unit) {
    val cfg by vm.view.collectAsState()
    val reports by vm.reports.collectAsState()
    val check = reports.values.flatMap { it.checks }.firstOrNull { it.key == e.key }
    if (check != null) {
        CheckSheet(check, onDismiss, onOpen, LocalContext.current::openOutside)
    } else {
        EyeSheet(e, agentHosts(cfg, reports).firstOrNull { it.second.name == e.host }?.second, fixing, onDismiss)
    }
}

/** The service that [e] is about, if it is about one. */
private fun serviceOf(e: Eye, cfg: Config): Service? = if (e.kind == Eye.SERVICE) cfg.services.firstOrNull { Eyes.keyOf(it) == e.key } else null

/** The latest about [e], which was picked a while ago. */
private fun asItIs(e: Eye, eyes: List<Eye>): Eye = eyes.firstOrNull { it.key == e.key } ?: e

@Composable
private fun FixService(s: Service, eyes: List<Eye>, fixing: FixState) {
    val eye = eyes.firstOrNull { it.key == Eyes.keyOf(s) } ?: return
    FixButton(eye, fixing, Modifier.padding(top = 8.dp))
}

/** How [s] runs and what its agent can do with it, with its logs on top once they are asked for. */
@Composable
private fun HowItRuns(vm: MainViewModel, s: Service, fixing: FixState) {
    val now by vm.serviceActions.now.collectAsState()
    val lock = LocalLock.current
    val view = LocalView.current
    DisposableEffect(s.id) {
        vm.serviceActions.open(s.id)
        onDispose { vm.serviceActions.close() }
    }
    val h = now?.takeIf { it.id == s.id } ?: return
    ControlPart(
        s.name,
        h,
        fixing.beat(Eyes.keyOf(s)) != null,
        onAction = { d ->
            val act = { vm.serviceActions.act(d) { well -> view.feel(well) } }
            if (d == ServiceAction.STOP) lock.ask("To stop ${s.name}", act) else act()
        },
        onRun = { f -> lock.ask("To run ${f.name}") { vm.serviceActions.run(f) { well -> view.feel(well) } } },
        onAuto = vm.serviceActions::auto,
        onLogs = { h.control?.logs?.firstOrNull()?.let { vm.serviceActions.read(it.id) } },
    )
    h.log?.let { LogSheet(s.name, h.control?.logs.orEmpty(), it, vm.serviceActions::read, vm.serviceActions::closeLog) }
}

private fun View.feel(well: Boolean) {
    // Older phones have no such feedback.
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) performHapticFeedback(if (well) HapticFeedbackConstants.CONFIRM else HapticFeedbackConstants.REJECT)
}

/** What can be started again, and how that goes. The phone says in the hand whether it worked. */
@Composable
private fun rememberFixState(vm: MainViewModel): FixState {
    val fixes by vm.fixes.collectAsState()
    val efforts by vm.efforts.collectAsState()
    val view = LocalView.current
    return remember(fixes, efforts) {
        FixState(fixes, efforts) { e -> vm.fix(e) { well -> view.feel(well) } }
    }
}

@Composable
private fun DashboardBar(openDrawer: () -> Unit, onRefresh: () -> Unit, badges: @Composable () -> Unit) {
    Column(Modifier.background(Tok.Canvas).statusBarsPadding().padding(start = 4.dp, end = 8.dp, top = 4.dp, bottom = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = openDrawer) { Icon(Icons.Filled.Menu, "Menu", tint = Tok.InkSubtle) }
            Text(
                "Argus",
                style = MaterialTheme.typography.headlineMedium.copy(
                    brush = androidx.compose.ui.graphics.Brush.linearGradient(listOf(Tok.Sky, Tok.Primary)),
                ),
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = onRefresh) { Icon(Icons.Filled.Refresh, "Refresh", tint = Tok.InkSubtle) }
        }
        Row(Modifier.padding(start = 16.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) { badges() }
    }
}

@Composable
private fun BarBadges(cfg: Config, status: Map<String, ServiceStatus>, away: Away?, network: String) {
    if (cfg.services.isNotEmpty()) OnlineBadge(cfg, status, away)
    if (network.isNotBlank()) Badge(network, color = Tok.InkSubtle)
}

@Composable
private fun OnlineBadge(cfg: Config, status: Map<String, ServiceStatus>, away: Away?) {
    val hidden = cfg.services.count { status[it.id]?.hidden == true }
    val total = cfg.services.size - hidden
    val up = cfg.services.count { status[it.id]?.online == true }
    when {
        status.isEmpty() -> Badge("Checking…", color = Tok.InkSubtle)
        away == Away.OFFLINE -> Badge("Offline", color = Tok.InkSubtle)
        away == Away.NOT_ALLOWED -> Badge("Not allowed", color = Tok.InkSubtle)
        away == Away.VPN_OFF -> Badge("VPN off", color = Tok.InkSubtle)
        away == Away.ELSEWHERE -> Badge("Out of reach", color = Tok.InkSubtle)
        up == total && cfg.services.any { status[it.id]?.stranger == true } -> Badge("Not paired", color = Tok.Warning)
        up == total && hidden > 0 -> Badge("$up online · $hidden out of sight", color = Tok.InkSubtle)
        up == total -> Badge("All $total online", color = Online)
        else -> Badge("${total - up} down · $up/$total", color = Offline)
    }
}

/** One item over the whole width. */
private fun LazyGridScope.wide(key: Any? = null, content: @Composable () -> Unit) = item(span = { GridItemSpan(maxLineSpan) }, key = key) { content() }

/** What happened in the time that can be looked back at, once an agent has told. [onGo] is called when something is picked. */
private fun LazyGridScope.happeningsSection(look: LookBack, onGo: () -> Unit) {
    val past = look.past ?: return
    wide("happenings") {
        Column {
            SectionTitle("What happened", past.events.size.takeIf { it > 0 }?.toString())
            Spacer(Modifier.height(6.dp))
            HappeningsCard(look, past, onGo)
        }
    }
}

private fun LazyGridScope.nowSection(now: NowData, folded: Boolean, title: @Composable (String?) -> Unit, onService: (String) -> Unit) {
    if (now.isEmpty) return
    wide("now") {
        Column {
            title(null)
            if (folded) return@Column
            Spacer(Modifier.height(6.dp))
            NowPanel(now, onService)
        }
    }
}

private fun LazyGridScope.terminalSection(
    terminals: List<SshTarget>,
    folded: Boolean,
    title: @Composable (String?) -> Unit,
    card: @Composable LazyGridItemScope.(SshTarget) -> Unit,
) {
    if (terminals.isEmpty()) return
    wide("terminals") { title(null) }
    if (!folded) items(terminals, key = { it.orderKey }) { card(it) }
}

/** The services of each machine, which fold by themselves, then those whose machine is gone. */
private fun LazyGridScope.serviceSections(
    cfg: Config,
    status: Map<String, ServiceStatus>,
    title: @Composable (String, String?, String) -> Unit,
    card: @Composable LazyGridItemScope.(Service) -> Unit,
) {
    val groups = cfg.services.groupBy { it.hostId }
    cfg.hosts.forEach { h ->
        val list = groups[h.id] ?: return@forEach
        val up = list.count { status[it.id]?.online == true }
        val seen = list.count { status[it.id]?.hidden != true }
        val any = list.any { status[it.id]?.hidden == false }
        wide("h-" + h.id) { title(h.name, if (any) "$up/$seen" else null, h.orderKey) }
        if (h.orderKey !in cfg.folded) items(list, key = { it.orderKey }) { card(it) }
    }
    val orphans = cfg.services.filter { cfg.host(it.hostId) == null }
    if (orphans.isEmpty()) return
    wide("orphans") { title("Without a machine", null, ORPHANS) }
    if (ORPHANS !in cfg.folded) items(orphans, key = { it.orderKey }) { card(it) }
}

private const val ORPHANS = "h:"

/** What to set up next. */
private fun LazyGridScope.hints(cfg: Config, now: NowData, onSettings: () -> Unit) {
    if (cfg.services.isEmpty() && cfg.ssh.isEmpty()) {
        wide("start") { GettingStarted(onSettings) }
        return
    }
    if (now.isEmpty && now.needsKey.isNotEmpty()) {
        wide {
            Tip(
                "add API keys for ${now.needsKey.joinToString()} in Settings to see downloads, streams and upcoming releases here. If they come from an Argus Agent, switch on Share API keys and SSH logins there: in its window under Phone, or on its page under Settings.",
                onSettings,
            )
        }
    }
    if (cfg.ssh.isEmpty()) wide { Tip("add SSH terminals in Settings.", onSettings) }
}

/** Asks once about every network whether keys may travel over it without HTTPS. */
@Composable
private fun WhoseNetwork(id: String, onAnswer: (Boolean) -> Unit) {
    val named = id.startsWith(KeyRoad.WIFI)
    Panel(Modifier.fillMaxWidth(), padding = 14.dp) {
        Text(if (named) "Is the Wi-Fi ${KeyRoad.nameOf(id)} yours?" else "Is this Wi-Fi yours?", style = MaterialTheme.typography.titleSmall)
        Text(
            "Some of your services have no HTTPS, so others in the same network could read their keys. Argus sends those keys only in your own network or through a VPN.",
            style = MaterialTheme.typography.bodySmall,
            color = Tok.InkMuted,
            modifier = Modifier.padding(top = 4.dp),
        )
        if (!named) {
            Text(
                "Argus only knows it by its router, $id, which others may have too. Allow reading the Wi-Fi name under Machines in Settings to tell them apart.",
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkSubtle,
                modifier = Modifier.padding(top = 4.dp),
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { onAnswer(true) }) { Text("Yes, send keys here") }
            TextButton(onClick = { onAnswer(false) }) { Text("No") }
        }
    }
}

@Composable
private fun Tip(text: String, onClick: () -> Unit) {
    Text("Tip: $text", style = MaterialTheme.typography.bodySmall, color = Tok.InkTertiary, modifier = Modifier.clickable(onClick = onClick).padding(4.dp))
}

/** With [onFold], a tap leaves only this title of its section, or brings the rest back. */
@Composable
private fun SectionTitle(text: String, count: String?, folded: Boolean = false, onHold: (() -> Unit)? = null, onFold: (() -> Unit)? = null) {
    val tap = if (onFold == null) {
        Modifier
    } else {
        Modifier.combinedClickable(
            onClickLabel = if (folded) "Show" else "Fold",
            onLongClickLabel = "Arrange the overview",
            onLongClick = onHold,
            onClick = onFold,
        )
    }
    Row(
        Modifier.fillMaxWidth().then(tap).padding(top = 14.dp, bottom = if (onFold == null) 2.dp else 6.dp, start = 2.dp, end = 2.dp)
            .semantics(mergeDescendants = true) {
                heading()
                if (folded) stateDescription = "folded"
            },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(width = 3.dp, height = 12.dp).background(Tok.Sky, RoundedCornerShape(2.dp)))
        Spacer(Modifier.width(8.dp))
        Text(text.uppercase(), style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle, modifier = Modifier.weight(1f))
        if (count != null) Text(count, style = MaterialTheme.typography.labelMedium.copy(fontFamily = Mono), color = Tok.InkTertiary)
        if (onFold !=
            null
        ) {
            Icon(
                if (folded) Icons.Filled.KeyboardArrowDown else Icons.Filled.KeyboardArrowUp,
                null,
                Modifier.padding(start = 4.dp).size(16.dp),
                tint = Tok.InkTertiary,
            )
        }
    }
}

@Composable
private fun Dot(color: Color, size: Int = 10) {
    Box(Modifier.size(size.dp).background(color, CircleShape))
}

@Composable
private fun SshCard(t: SshTarget, reachable: Boolean?, modifier: Modifier, onClick: () -> Unit) {
    val state = when (reachable) {
        true -> "reachable"
        false -> "unreachable"
        null -> "checking"
    }
    Panel(Modifier.fillMaxWidth().semantics(mergeDescendants = true) { stateDescription = state }, onClick = onClick, padding = 10.dp, gestures = modifier) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(">_", style = MaterialTheme.typography.labelLarge.copy(fontFamily = Mono), color = Tok.Sky)
            Spacer(Modifier.width(8.dp))
            Column(Modifier.weight(1f)) {
                Text(t.name, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(t.username, style = MaterialTheme.typography.labelSmall, color = Tok.InkSubtle, maxLines = 1)
            }
            Dot(
                when (reachable) {
                    true -> Online
                    false -> Offline
                    null -> Unknown
                },
                7,
            )
        }
    }
}

internal fun colorOf(st: ServiceStatus?): Color = when {
    st == null || st.hidden -> Unknown
    st.stranger -> Tok.Warning
    st.online -> Online
    else -> Offline
}

private fun stateOf(st: ServiceStatus?): String = when {
    st == null -> "checking"
    st.hidden -> "out of sight"
    st.stranger -> "not paired"
    st.online -> "online"
    else -> "offline"
}

/** What there is to say about a service: what's wrong, or else its own facts, or else what it is. */
private fun lineOf(st: ServiceStatus?, type: String): String = when {
    st == null -> Eyes.CHECKING
    st.hidden -> Eyes.HIDDEN
    !st.online -> listOfNotNull(st.error, st.via).joinToString(" · ").ifEmpty { stateOf(st) }
    st.stranger -> "pair this phone again" // short enough for the card
    st.certificate != null -> "certificate ${st.certificate}"
    st.details.isNotEmpty() -> st.details.filter { it.first != "server" && it.first != "alive" }.take(3)
        .joinToString(" · ") { (k, v) -> if (k == "version") "v" + v.removePrefix("v") else "$k $v" }
    else -> st.via?.takeIf { it != AgentServices.VIA } ?: type
}

@Composable
private fun ServiceCard(name: String, type: String, st: ServiceStatus?, up: History.Summary?, modifier: Modifier, onClick: () -> Unit) {
    val accent = colorOf(st)
    Panel(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) { stateDescription = stateOf(st) },
        onClick = onClick,
        padding = 10.dp,
        accent = accent,
        gestures = modifier,
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Dot(accent, 7)
            Spacer(Modifier.width(8.dp))
            Text(name, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            st?.latencyMs?.let { Text("${it}ms", style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono), color = Tok.InkTertiary) }
        }
        Text(
            lineOf(st, type),
            style = MaterialTheme.typography.labelSmall,
            color = if (accent == Offline) Offline else Tok.InkSubtle,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = 15.dp, top = 3.dp),
        )
        if (up != null && up.buckets.count { it != null } >= 2) UptimeLine(up)
    }
}

@Composable
private fun UptimeLine(up: History.Summary) {
    Row(Modifier.padding(start = 15.dp, top = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        UptimeBar(up.buckets, Modifier.weight(1f).height(4.dp), gap = 1.dp)
        up.day?.let {
            Spacer(Modifier.width(6.dp))
            Text(
                pct(it),
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono, fontSize = 10.sp),
                color = if (it >= UP_WELL) {
                    Tok.InkTertiary
                } else if (it >= UP_BADLY) {
                    Tok.Warning
                } else {
                    Offline
                },
            )
        }
    }
}

private fun pct(f: Float): String = if (f >= 0.9995f) "100%" else "%.1f%%".format(f * 100)

/** From this share of good checks on it is green, and from the second one on amber. The agent judges in the same way. */
private const val UP_WELL = 0.995f
private const val UP_BADLY = 0.9f

/** A row of small segments, one for each hour: green when it was up, red when it was down, amber in between, dim without data. */
@Composable
internal fun UptimeBar(buckets: List<Float?>, modifier: Modifier, gap: androidx.compose.ui.unit.Dp = 2.dp) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(gap)) {
        buckets.forEach { b ->
            val c = when {
                b == null -> Tok.Surface3
                b >= UP_WELL -> Online
                b >= UP_BADLY -> Tok.Warning
                else -> Offline
            }
            Box(Modifier.weight(1f).fillMaxHeight().background(c, RoundedCornerShape(1.dp)))
        }
    }
}

@Composable
private fun NowPanel(now: NowData, onService: (String) -> Unit) {
    val blocks = listOf(
        Triple("Streaming", Tok.Sky, now.streams),
        Triple("Downloading", Tok.Primary, now.downloads),
        Triple("Coming up", Tok.InkSubtle, now.upcoming),
    ).filter { it.third.isNotEmpty() }
    Panel(Modifier.fillMaxWidth(), padding = 12.dp) {
        if (now.upcoming.isEmpty() && now.calendarChecked) {
            Text("Nothing coming up in Sonarr or Radarr this week", style = MaterialTheme.typography.labelMedium, color = Tok.InkTertiary)
            if (blocks.isNotEmpty()) Spacer(Modifier.height(12.dp))
        }
        blocks.forEachIndexed { i, (label, color, items) ->
            if (i > 0) Spacer(Modifier.height(12.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(6.dp).background(color, CircleShape))
                Spacer(Modifier.width(6.dp))
                Text(label, style = MaterialTheme.typography.labelMedium, color = Tok.InkSubtle)
            }
            items.forEach { NowRow(it, color) { onService(it.serviceId) } }
        }
    }
}

@Composable
private fun NowRow(item: NowItem, color: Color, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(start = 12.dp, top = 6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                item.title,
                style = MaterialTheme.typography.bodyMedium,
                color = Tok.Ink,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (item.tag.isNotBlank()) {
                Spacer(Modifier.width(8.dp))
                Text(item.tag, style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono), color = Tok.InkTertiary)
            }
        }
        Text(item.subtitle, style = MaterialTheme.typography.labelSmall, color = Tok.InkSubtle, maxLines = 1, overflow = TextOverflow.Ellipsis)
        item.progress?.let { p ->
            Box(Modifier.padding(top = 4.dp).fillMaxWidth().height(3.dp).background(Tok.Surface3, RoundedCornerShape(2.dp))) {
                Box(Modifier.fillMaxWidth(p.coerceIn(0f, 1f)).fillMaxHeight().background(color, RoundedCornerShape(2.dp)))
            }
        }
    }
}

@Composable
internal fun PasswordDialog(t: SshTarget, onDismiss: () -> Unit, onConnect: (String, Boolean) -> Unit) {
    var pw by remember { mutableStateOf(t.password) }
    var save by remember { mutableStateOf(t.savePassword) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Connect to ${t.name}") },
        text = {
            Column {
                Text("${t.username}@${t.name}", style = MaterialTheme.typography.bodySmall)
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(
                    pw,
                    { pw = it },
                    label = { Text(if (t.privateKey.isNotBlank()) "Key passphrase / password" else "Password") },
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                )
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { save = !save }) {
                    Checkbox(save, { save = it })
                    Text("Save password on this phone")
                }
            }
        },
        confirmButton = { TextButton(onClick = { onConnect(pw, save) }) { Text("Connect") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

/** What a service is, the way it answered and what's wrong with it, in one line. */
private fun aboutOf(s: Service, st: ServiceStatus?): String = listOfNotNull(
    s.type.label,
    st?.via?.let { "via $it" },
    st?.latencyMs?.let { "$it ms" },
    st?.httpCode?.takeIf { st.online }?.let { "HTTP $it" },
    if (st?.hidden == true) {
        Eyes.HIDDEN
    } else if (st?.online == false) {
        st.error
    } else {
        null
    },
    st?.certificate?.let { "its certificate $it" },
).joinToString(" · ")

@Composable
private fun UptimePart(up: History.Summary) {
    Spacer(Modifier.height(14.dp))
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("UPTIME", style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle, modifier = Modifier.weight(1f))
        Text(
            listOfNotNull(up.day?.let { "24h ${pct(it)}" }, up.week?.let { "7d ${pct(it)}" }).joinToString("  ·  "),
            style = MaterialTheme.typography.labelMedium.copy(fontFamily = Mono),
            color = Tok.InkMuted,
        )
    }
    Spacer(Modifier.height(6.dp))
    UptimeBar(up.buckets, Modifier.fillMaxWidth().height(14.dp))
    Row(Modifier.fillMaxWidth().padding(top = 2.dp)) {
        Text("24h ago", style = MaterialTheme.typography.labelSmall, color = Tok.InkTertiary, modifier = Modifier.weight(1f))
        Text("now", style = MaterialTheme.typography.labelSmall, color = Tok.InkTertiary)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ActionsPart(s: Service, online: Boolean, onAction: (QuickAction) -> Unit) {
    val actions = Actions.forService(s)
    if (actions.isEmpty()) return
    var asked by remember { mutableStateOf<QuickAction?>(null) }
    Spacer(Modifier.height(16.dp))
    Text("ACTIONS", style = MaterialTheme.typography.titleSmall, color = Tok.InkSubtle)
    Spacer(Modifier.height(6.dp))
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        actions.forEach { a ->
            FilledTonalButton(onClick = { if (a.asks == null) onAction(a) else asked = a }, enabled = online) { Text(a.label) }
        }
    }
    if (actions.any { it.needsKey } && s.apiKey.isBlank()) {
        Text(
            "Add the ${s.type.keyHint.ifBlank { "API key" }} in Settings to use these.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
    asked?.let { a ->
        AlertDialog(
            onDismissRequest = { asked = null },
            title = { Text("${a.label}?") },
            text = { Text(a.asks.orEmpty()) },
            confirmButton = {
                TextButton(onClick = {
                    asked = null
                    onAction(a)
                }) { Text(a.label) }
            },
            dismissButton = { TextButton(onClick = { asked = null }) { Text("Cancel") } },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ServiceSheet(
    s: Service,
    st: ServiceStatus?,
    up: History.Summary?,
    mend: @Composable () -> Unit,
    runs: @Composable () -> Unit,
    onDismiss: () -> Unit,
    onOpen: (String) -> Unit,
    onOpenExternal: (String) -> Unit,
    onAction: (QuickAction) -> Unit,
) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Surface1) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 24.dp).navigationBarsPadding()) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Dot(colorOf(st), 12)
                Spacer(Modifier.width(10.dp))
                Text(s.name, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            }
            Text(aboutOf(s, st), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            st?.url?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.outline) }
            mend()
            if (up != null && (up.day != null || up.week != null)) UptimePart(up)
            Spacer(Modifier.height(12.dp))
            st?.details?.forEach { (k, v) ->
                Row(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                    Text(k, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    Text(v, fontWeight = FontWeight.Medium)
                }
            }
            ActionsPart(s, st?.online == true, onAction)
            runs()
            Spacer(Modifier.height(16.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = { st?.url?.let(onOpen) }, enabled = st?.url != null, modifier = Modifier.weight(1f)) { Text("Open in tab") }
                androidx.compose.material3.OutlinedButton(onClick = { st?.url?.let(onOpenExternal) }, enabled = st?.url != null) { Text("Chrome") }
            }
        }
    }
}
