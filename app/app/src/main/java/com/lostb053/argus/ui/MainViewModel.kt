package com.lostb053.argus.ui

import android.app.Application
import androidx.compose.runtime.mutableFloatStateOf
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.lostb053.argus.alerts.AlertWorker
import com.lostb053.argus.alerts.Pauses
import com.lostb053.argus.alerts.backgroundMinutes
import com.lostb053.argus.browser.BrowserTabs
import com.lostb053.argus.data.Backup
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.History
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.Store
import com.lostb053.argus.data.orderAfterMove
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.AgentCatalog
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.Controls
import com.lostb053.argus.net.agent.CustomFix
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.Fix
import com.lostb053.argus.net.agent.Fixes
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.LoadHistory
import com.lostb053.argus.net.agent.Merged
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.net.agent.PairingCode
import com.lostb053.argus.net.agent.Pin
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.net.agent.Rewind
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.net.network.Resolver
import com.lostb053.argus.net.network.WifiInfo
import com.lostb053.argus.net.network.WireGuard
import com.lostb053.argus.net.services.Actions
import com.lostb053.argus.net.services.Activity
import com.lostb053.argus.net.services.KeyFetcher
import com.lostb053.argus.net.services.NowData
import com.lostb053.argus.net.services.QuickAction
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.net.services.StatusChecker
import com.lostb053.argus.ssh.Sessions
import com.lostb053.argus.ssh.SshSession
import com.lostb053.argus.ui.common.Guard
import com.lostb053.argus.ui.overview.Effort
import com.lostb053.argus.ui.overview.VpnStep
import com.lostb053.argus.ui.overview.agentHosts
import com.lostb053.argus.ui.overview.many
import com.lostb053.argus.ui.overview.was
import com.lostb053.argus.ui.services.ServiceActions
import com.lostb053.argus.ui.settings.PairResult
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject

class MainViewModel(app: Application) : AndroidViewModel(app) {
    private val store = Store(app)

    private val _config = MutableStateFlow(store.load())
    val config: StateFlow<Config> = _config

    /** Who holds the phone, as far as that was asked. */
    val guard = Guard(store.locked, android.os.SystemClock::elapsedRealtime)

    fun setLock(on: Boolean) {
        store.locked = on
        guard.want(on)
    }

    /** A problem with saved settings found at startup (unreadable config, no secure storage), shown once. Mostly there is none. */
    val storageProblem = store.problem

    /** What each Argus Agent watches, by the agent's service id. Starts with the last known list. */
    private var catalogs: Map<String, AgentCatalog> = AgentServices.fromCache(store.agentCache)
    private var merged: Merged = AgentServices.merge(_config.value, catalogs)

    /** [config] plus the services of every agent: what the dashboard shows. Settings edit [config] only. */
    private val _view = MutableStateFlow(merged.config)
    val view: StateFlow<Config> = _view

    private val _status = MutableStateFlow<Map<String, ServiceStatus>>(emptyMap())
    val status: StateFlow<Map<String, ServiceStatus>> = _status

    private val _sshReachable = MutableStateFlow<Map<String, Boolean>>(emptyMap())
    val sshReachable: StateFlow<Map<String, Boolean>> = _sshReachable

    private val _refreshing = MutableStateFlow(false)

    /** Whether somebody asked for a look and is waiting for it. */
    val refreshing: StateFlow<Boolean> = _refreshing

    private val _network = MutableStateFlow("")
    val network: StateFlow<String> = _network

    private val _now = MutableStateFlow(NowData())
    val now: StateFlow<NowData> = _now

    private val _uptime = MutableStateFlow<Map<String, History.Summary>>(emptyMap())
    val uptime: StateFlow<Map<String, History.Summary>> = _uptime

    /** What each Argus Agent reports, by service id. Starts with what they were last seen to watch. */
    private val _reports = MutableStateFlow(Eyes.fromCache(store.eyesCache))
    val reports: StateFlow<Map<String, Report>> = _reports

    /** Why nothing can be seen from here, or null when the results say how things are. */
    private val _away = MutableStateFlow<Away?>(null)
    val away: StateFlow<Away?> = _away

    /** What the agents can start again of what is in trouble, by the key of its feather. */
    private val _fixes = MutableStateFlow<Map<String, Fix>>(emptyMap())
    val fixes: StateFlow<Map<String, Fix>> = _fixes

    /** What was asked for here, and how it goes. */
    private val _efforts = MutableStateFlow<Map<String, Effort>>(emptyMap())
    val efforts: StateFlow<Map<String, Effort>> = _efforts

    /** The scripts that were run from here, by agent and key, and how that went: null for as long as they run. */
    private val _runs = MutableStateFlow<Map<String, Outcome?>>(emptyMap())
    val runs: StateFlow<Map<String, Outcome?>> = _runs

    private val _vpnStep = MutableStateFlow(VpnStep.IDLE)
    internal val vpnStep: StateFlow<VpnStep> = _vpnStep

    /** How many days the overview can look back. */
    private val _days = MutableStateFlow(1)
    val days: StateFlow<Int> = _days

    /** What the agents remember of them, or null when none of them does. */
    private val _rewind = MutableStateFlow<Rewind?>(null)
    val rewind: StateFlow<Rewind?> = _rewind

    /** What each agent remembers, and when it was read: there is something new every ten minutes. Null from one that is too old. */
    private val pasts = java.util.concurrent.ConcurrentHashMap<String, Pair<Long, Rewind?>>()

    /** The same for the last day's CPU and memory, for as long as that isn't among it. */
    private val loads = java.util.concurrent.ConcurrentHashMap<String, Pair<Long, Map<String, LoadHistory>>>()

    private val picks = java.util.concurrent.ConcurrentHashMap<String, com.lostb053.argus.data.Address>()
    private var pickKey = ""

    private var autoJob: Job? = null
    private var refreshJob: Job? = null
    private var stopWatching: (() -> Unit)? = null

    init {
        KeyRoad.start(app, store)
        BrowserTabs.agents = agentPins(_config.value)
        scheduleBackground()
    }

    private fun scheduleBackground() = AlertWorker.schedule(getApplication(), backgroundMinutes(_config.value, store.alertsEnabled, store.updateCheck))

    /** Everything once and whenever the network changes, then once a minute what an agent doesn't already know. */
    fun startAutoRefresh() {
        if (autoJob?.isActive == true) return
        autoJob = viewModelScope.launch {
            refresh()
            while (true) {
                delay(60_000)
                refresh(everything = false)
            }
        }
        stopWatching = WifiInfo.watch(getApplication()) {
            viewModelScope.launch {
                delay(SETTLE_MILLIS)
                refreshJob?.join() // it may have asked through the old network
                refresh()
            }
        }
    }

    fun stopAutoRefresh() {
        autoJob?.cancel()
        autoJob = null
        stopWatching?.invoke()
        stopWatching = null
    }

    /** Turns on the WireGuard tunnel from the settings and waits for it. What it leads to is then looked at again. */
    fun turnOnVpn() {
        if (_vpnStep.value == VpnStep.WAITING) return
        viewModelScope.launch {
            _vpnStep.value = VpnStep.WAITING
            val ctx = getApplication<Application>()
            WireGuard.turnOn(ctx, _config.value.vpnTunnel)
            val on = withTimeoutOrNull(VPN_MILLIS) {
                while (!WifiInfo.onVpn(ctx)) delay(250)
                true
            } != null
            // It is on before the other end has answered, so the first look may come too early.
            var looks = 0
            while (on && (looks == 0 || looks < 3 && !Away.answered(_view.value, _status.value))) {
                looks++
                delay(SETTLE_MILLIS)
                refreshJob?.join()
                refresh()
                refreshJob?.join()
            }
            _vpnStep.value = if (on) VpnStep.IDLE else VpnStep.FAILED
        }
    }

    /** Has an agent start [eye] again, and tells [onDone] whether that worked. What came of it is listed for a moment. */
    fun fix(eye: Eye, onDone: (Boolean) -> Unit) {
        val fix = _fixes.value[eye.key] ?: return
        val agent = _config.value.services.firstOrNull { it.id == fix.agent } ?: return
        if (_efforts.value[eye.key]?.let { it.outcome == null } == true) return
        viewModelScope.launch {
            fun put(outcome: Outcome?) = _efforts.update { it + (eye.key to Effort(eye.level, outcome)) }
            put(null)
            val base = _status.value[agent.id]?.url
            val outcome = if (base ==
                null
            ) {
                Outcome(false, "The agent can't be reached right now.")
            } else {
                withContext(Dispatchers.IO) { Fixes.ask(base, agent, fix.key) }
            }
            put(outcome)
            onDone(outcome.well)
            refreshJob?.join() // it may have looked before
            refresh()
            refreshJob?.join()
            if (outcome.well) {
                delay(SAID_MILLIS)
                _efforts.update { it - eye.key }
            }
        }
    }

    /** Has the agent with this ID run a [fix] that somebody wrote, and tells [onDone] whether that worked. */
    fun run(agentId: String, fix: CustomFix, onDone: (Boolean) -> Unit) {
        val agent = _config.value.services.firstOrNull { it.id == agentId } ?: return
        val id = "$agentId/${fix.key}"
        if (id in _runs.value && _runs.value[id] == null) return
        viewModelScope.launch {
            _runs.update { it + (id to null) }
            val base = _status.value[agent.id]?.url
            val outcome = if (base ==
                null
            ) {
                Outcome(false, "The agent can't be reached right now.")
            } else {
                withContext(Dispatchers.IO) { Fixes.ask(base, agent, fix.key) }
            }
            _runs.update { it + (id to outcome) }
            onDone(outcome.well)
            refreshJob?.join() // it may have looked before
            refresh()
        }
    }

    /** Checks everything because somebody asked for it, and shows that it does. */
    fun refreshNow() {
        if (_refreshing.value) return
        _refreshing.value = true
        viewModelScope.launch {
            refreshJob?.join() // it may leave some to the agents
            refresh()
            refreshJob?.join()
            _refreshing.value = false
        }
    }

    /** Checks the services. Unless [everything] is asked for, those an agent has just checked are taken from it. */
    fun refresh(everything: Boolean = true) {
        if (refreshJob?.isActive == true) return
        refreshJob = viewModelScope.launch {
            val ctx = getApplication<Application>()
            val ssid = WifiInfo.currentSsid(ctx)
            val vpn = WifiInfo.onVpn(ctx)
            _network.value = networkText(ssid, vpn)
            var cfg = _view.value
            val moved = forgetAddressesOfOtherNetwork(ssid, vpn)
            val agentHosts = cfg.services.filter { it.type == ServiceType.AGENT }.map { it.hostId }.toSet()
            pickAddresses(cfg, cfg.hosts.filter { it.id in agentHosts }, ssid)
            // Agents first: they say which other services there are.
            suspend fun check(list: List<Service>, c: Config) =
                list.map { s -> async { s.id to StatusChecker.check(s, c.host(s.hostId), ssid, address = picks[s.hostId]) } }.awaitAll()
            val agents = check(cfg.services.filter { it.type == ServiceType.AGENT }, cfg).toMap()
            val answered = loadCatalogs(agents)
            cfg = _view.value
            pickAddresses(cfg, cfg.hosts.filter { it.id !in agentHosts }, ssid)
            val full = cfg
            val ssh = full.ssh.map { t ->
                async {
                    val h = full.host(t.hostId)
                    t.id to (h != null && Resolver.pick(h, t.port, ssid).second)
                }
            }
            val known = if (everything || moved) emptyMap() else AgentServices.checkedBy(answered, merged)
            val (skipped, asked) = full.services.filter { it.id !in agents }.partition { it.id in known }
            val direct = check(asked, full).toMap()
            val last = _status.value
            val mute = agents.filterValues { it.online }.keys - answered
            // The agent may reach a service that the phone can't.
            val st = agents + direct.mapValues { (id, s) -> AgentServices.seenBy(answered, merged, id, s, mute) } +
                skipped.associate { it.id to AgentServices.withoutAsking(known.getValue(it.id), last[it.id], urlOf(it, full, ssid)) }
            forgetDeadAddresses(full, st)
            val away = withContext(Dispatchers.IO) { WifiInfo.lookAround(ctx, store, full, st) }
            val seen = Away.hide(away, full, st)
            _away.value = away
            if (away == null && _vpnStep.value == VpnStep.FAILED) _vpnStep.value = VpnStep.IDLE
            _status.value = seen
            _sshReachable.value = ssh.awaitAll().toMap()
            _uptime.value = recordUptime(seen)
            _reports.value = fetchReports(full, seen, everything)
            _now.value = Activity.fetch(full, seen)
        }
    }

    private fun networkText(ssid: String?, vpn: Boolean): String =
        listOfNotNull(ssid?.let { "Wi-Fi: $it" }, if (vpn) "VPN on" else null).ifEmpty { listOf("Mobile / unknown network") }.joinToString(" · ")

    /** True when the phone is on another network than last time. */
    private fun forgetAddressesOfOtherNetwork(ssid: String?, vpn: Boolean): Boolean {
        val netKey = "${ssid.orEmpty()}|$vpn"
        if (netKey == pickKey) return false
        picks.clear()
        pickKey = netKey
        return true
    }

    private fun urlOf(s: Service, cfg: Config, ssid: String?): String? {
        val address = picks[s.hostId] ?: cfg.host(s.hostId)?.let { Resolver.ordered(it, ssid).firstOrNull() }
        return address?.let { StatusChecker.baseUrl(s, it.address) }
    }

    /** Probes each host once per network instead of once per service; the pick is reused while the network is unchanged. */
    private suspend fun pickAddresses(cfg: Config, hosts: List<Host>, ssid: String?) = coroutineScope {
        hosts.filter { !picks.containsKey(it.id) }.map { h ->
            async {
                val port = cfg.services.firstOrNull { it.hostId == h.id }?.port ?: cfg.ssh.firstOrNull { it.hostId == h.id }?.port ?: 22
                val (a, ok) = Resolver.pick(h, port, ssid)
                if (a != null && ok) picks[h.id] = a
            }
        }.awaitAll()
    }

    /** If nothing on a host answered, its cached address may be stale: probe again next time. */
    private fun forgetDeadAddresses(cfg: Config, st: Map<String, ServiceStatus>) {
        cfg.services.groupBy { it.hostId }.forEach { (host, list) -> if (list.none { st[it.id]?.answered == true }) picks.remove(host) }
    }

    /** Adds this round to the phone's own history. What can't be seen from here isn't counted, and neither is everything being down. */
    private suspend fun recordUptime(st: Map<String, ServiceStatus>): Map<String, History.Summary> = withContext(Dispatchers.IO) {
        val ctx = getApplication<Application>()
        val own = _config.value.services.map { it.id }.toSet()
        if (st.values.any { it.online }) History.record(ctx, st.filter { (id, s) -> id in own && !s.hidden }.mapValues { it.value.online })
        History.all(ctx, own) + merged.uptime
    }

    /** Asks every agent that answered for its services, and returns those that sent them. The others keep their last known list. */
    private suspend fun loadCatalogs(st: Map<String, ServiceStatus>): Set<String> {
        val agents = _config.value.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() }
        val fresh = withContext(Dispatchers.IO) {
            agents.map { a ->
                async { st[a.id]?.takeIf { it.online }?.url?.let { AgentServices.fetch(it, a, catalogs[a.id]) }?.let { a.id to it } }
            }.awaitAll().filterNotNull().toMap()
        }
        val ids = agents.map { it.id }.toSet()
        catalogs = catalogs.filterKeys { it in ids } + fresh
        withContext(Dispatchers.IO) { agents.forEach { a -> st[a.id]?.takeIf { a.id in fresh }?.url?.let { tellKey(it, a) } } }
        store.agentCache = AgentServices.toCache(catalogs)
        remerge()
        return fresh.keys
    }

    /** Agents that were asked in this run of the app to let the phone's own SSH key in. */
    private val told = mutableSetOf<String>()

    /** One that this phone was paired with before it had a key learns of it here. */
    private fun tellKey(base: String, agent: Service) {
        if (Pin.split(agent.apiKey).second == null || !told.add(agent.id + agent.apiKey)) return
        val key = store.phoneKey() ?: return
        Agent.attempt("telling the agent this phone's SSH key") {
            StatusChecker.put("$base/v1/me/key", JSONObject().put("key", key.public).toString(), Agent.auth(agent.apiKey))
        }
    }

    private fun remerge() {
        merged = AgentServices.merge(_config.value, catalogs)
        BrowserTabs.agents = agentPins(_config.value)
        _view.value = merged.config
    }

    /** How many services [agentId] brings, for its line in Settings. */
    fun servicesFrom(agentId: String): Int = catalogs[agentId]?.services?.size ?: 0

    /** Gets a login from the agent in [code], adds it and reads its services. */
    fun pair(code: PairingCode, onDone: (PairResult) -> Unit) {
        viewModelScope.launch {
            val ctx = getApplication<Application>()
            val before = code.before(_config.value)
            val (address, there) = Resolver.pick(Host("", code.name, code.addresses), code.port, WifiInfo.currentSsid(ctx))
            if (code.shared == null && !there) {
                onDone(
                    PairResult(
                        "${code.name} doesn't answer, so nothing was changed. Check that this phone is on the home network or VPN, and that the agent's port is open in its firewall. Then scan the code again.",
                    ),
                )
                return@launch
            }
            val (login, why) = withContext(Dispatchers.IO) {
                Agent.attempt("pairing") { code.enter(address?.address.orEmpty(), phoneName(ctx), store.phoneKey()?.public.orEmpty()) }
            } ?: (null to "the connection broke off, or another agent answered than the one that showed the code")
            if (login == null) {
                onDone(PairResult("${code.name} didn't let this phone in: $why."))
                return@launch
            }
            val (cfg, agent) = code.addTo(_config.value, login)
            update(cfg)
            // The login it had before would only stay in the agent's list.
            if (before != null && Pin.split(before.apiKey).second == code.fingerprint) {
                withContext(Dispatchers.IO) {
                    Agent.attempt("signing the old login out") {
                        StatusChecker.delete("${StatusChecker.baseUrl(agent, address?.address.orEmpty())}/v1/me", Agent.auth(before.apiKey))
                    }
                }
            }
            // A refresh may be on its way with the old config: let it finish, then ask with the new one.
            refreshJob?.join()
            refresh()
            refreshJob?.join()
            val catalog = catalogs[agent.id]
            val st = _status.value[agent.id]
            if (catalog != null) {
                update(AgentServices.addTerminals(_config.value, catalog))
                refresh()
            }
            onDone(
                when {
                    st?.online != true -> PairResult(
                        "Saved, but ${code.name} doesn't answer right now. Check that this phone is on the home network or VPN, and that the agent's port is open in its firewall.",
                    )
                    catalog == null -> PairResult("Connected to ${code.name}. It has no service list.")
                    else -> PairResult(
                        "Connected to ${code.name}: ${many(catalog.services.size, "service")}, ${many(catalog.terminals.size, "terminal")}" +
                            (if (catalog.keysShared) ", ${many(catalog.apiKeyCount, "API key")}." else ". Key sharing is off in the agent."),
                        AgentServices.replaceable(_config.value, catalog),
                    )
                },
            )
        }
    }

    /** What this phone is called in its settings, or else its model. */
    private fun phoneName(ctx: Application): String =
        android.provider.Settings.Global.getString(ctx.contentResolver, android.provider.Settings.Global.DEVICE_NAME)?.ifBlank { null }
            ?: android.os.Build.MODEL
            ?: "Android phone"

    fun removeServices(list: List<Service>) {
        val ids = list.map { it.id }.toSet()
        update(_config.value.let { c -> c.copy(services = c.services.filter { it.id !in ids }) })
        refresh()
    }

    /** Reads every online Argus Agent service that has a token. Of the others only what they watch is kept. */
    private suspend fun fetchReports(cfg: Config, st: Map<String, ServiceStatus>, everything: Boolean): Map<String, Report> = withContext(Dispatchers.IO) {
        val before = _reports.value
        val agents = agentsOf(cfg)
        val now = agents.mapNotNull { s ->
            val fresh = st[s.id]?.takeIf { it.online }?.url?.let { base ->
                val load = pastOf(base, s, everything)?.lastDay() ?: loadOf(base, s, everything)
                Agent.attempt("reading the status") { Agent.fetchWithReliability(base, s.apiKey) }
                    ?.let { r -> r.copy(hosts = r.hosts.map { it.copy(load = load[it.name]) }) }
            }
            (fresh ?: before[s.id]?.let { r -> Report(emptyList(), r.eyes.map { it.copy(level = Level.UNKNOWN, note = "no news") }) })?.let { s.id to it }
        }.toMap()
        fun keys(reports: Map<String, Report>) = reports.mapValues { (_, r) -> r.eyes.map { it.key } }
        if (keys(now) != keys(before)) store.eyesCache = Eyes.toCache(now)
        val fixes = Fixes.all(_config.value, catalogs, now)
        _fixes.value = fixes
        // Why something could not be started is of interest for as long as it is down.
        _efforts.update { all -> all.filter { (key, e) -> e.outcome?.well != false || key in fixes } }
        _rewind.value = Rewind.merge(agents.mapNotNull { pasts[it.id]?.second })
        now
    }

    private fun agentPins(cfg: Config): Set<String> = cfg.services.filter { it.type == ServiceType.AGENT }.mapNotNull { Pin.split(it.apiKey).second }.toSet()

    private fun agentsOf(cfg: Config) = cfg.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() }

    /** Has the overview look back over the last so many [days]. */
    fun lookBack(days: Int) {
        if (days == _days.value) return
        _days.value = days
        pasts.clear()
        viewModelScope.launch(Dispatchers.IO) {
            val agents = agentsOf(_view.value)
            agents.forEach { a -> _status.value[a.id]?.takeIf { it.online }?.url?.let { pastOf(it, a, true) } }
            if (days == _days.value) _rewind.value = Rewind.merge(agents.mapNotNull { pasts[it.id]?.second })
        }
    }

    private fun pastOf(base: String, agent: Service, again: Boolean): Rewind? {
        val now = System.currentTimeMillis()
        val old = pasts[agent.id]
        if (old != null && !again && now - old.first < LOAD_MILLIS) return old.second
        val days = _days.value
        val read = Rewind.fetch(base, agent.apiKey, days * 24, AgentServices.idHere(_config.value, agent.id, catalogs[agent.id])) ?: old?.second
        if (days == _days.value) pasts[agent.id] = now to read
        return read
    }

    private fun loadOf(base: String, agent: Service, again: Boolean): Map<String, LoadHistory> {
        val now = System.currentTimeMillis()
        val old = loads[agent.id]
        if (old != null && !again && now - old.first < LOAD_MILLIS) return old.second
        return (LoadHistory.fetch(base, agent.apiKey) ?: old?.second.orEmpty()).also { loads[agent.id] = now to it }
    }

    fun update(cfg: Config) {
        _config.value = cfg
        store.save(cfg)
        remerge()
        scheduleBackground()
    }

    /** The network that keys weren't sent over, because nobody has said yet whose it is. */
    val asksNetwork: StateFlow<String?> = KeyRoad.asks

    fun answerNetwork(id: String, mine: Boolean) {
        if (mine) store.keyHomes += id else store.keyStrangers += id
        _networks.value = store.keyHomes to store.keyStrangers
        KeyRoad.answered()
        if (mine) refresh()
    }

    /** The networks that somebody has called their own, and those that somebody hasn't. */
    private val _networks = MutableStateFlow(store.keyHomes to store.keyStrangers)
    val networks: StateFlow<Pair<Set<String>, Set<String>>> = _networks

    /** The next time it is asked for them again. */
    fun forgetKeyNetworks() {
        store.keyHomes = emptySet()
        store.keyStrangers = emptySet()
        _networks.value = emptySet<String>() to emptySet()
    }

    /** Puts [key] where [target] is on the dashboard, if the two belong together. */
    fun move(key: String, target: String) {
        merged.config.orderAfterMove(key, target)?.let { update(_config.value.copy(order = it)) }
    }

    /** Shows only the title of a part of the dashboard, or all of it again. */
    fun fold(key: String) = _config.value.let { c -> update(c.copy(folded = if (key in c.folded) c.folded - key else c.folded + key)) }

    /** The name of the agent that brings the service or host [id], or null when it is set up on this phone. */
    fun agentOf(id: String): String? = _config.value.services.firstOrNull { it.type == ServiceType.AGENT && id.startsWith("${it.id}:") }?.name

    private val _alerts = MutableStateFlow(store.alertsEnabled)
    val alerts: StateFlow<Boolean> = _alerts

    /** The size of the text in the terminal. */
    val termSize = mutableFloatStateOf(store.termSize)

    fun resizeTerm(by: Int) {
        termSize.floatValue = (termSize.floatValue + by).coerceIn(7f, 24f)
        store.termSize = termSize.floatValue
    }

    private val _pauses = MutableStateFlow(store.pauses)
    val pauses: StateFlow<Map<String, Long>> = _pauses

    /** Has the phone say nothing about [key] for so many [hours], or go on when that is null. See Pauses. */
    fun pause(key: String, hours: Int?) {
        val now = System.currentTimeMillis()
        store.pauses = Pauses.with(store.pauses, key, hours?.let { now + it * 3_600_000L }, now)
        _pauses.value = store.pauses
    }

    private val _updateCheck = MutableStateFlow(store.updateCheck)
    val updateCheck: StateFlow<Boolean> = _updateCheck

    /** Where every service answers. */
    fun addresses(): List<String> = _status.value.values.mapNotNull { it.url }

    fun setUpdateCheck(on: Boolean) {
        store.updateCheck = on
        _updateCheck.value = on
        scheduleBackground()
    }

    fun setAlerts(on: Boolean) {
        store.alertsEnabled = on
        _alerts.value = on
        scheduleBackground()
    }

    /** What the agents can do with a single service, for the sheet about it. */
    val serviceActions = ServiceActions(viewModelScope, find = { id ->
        Controls.behind(_config.value, catalogs, id) { _status.value[it]?.url }
    }, done = {
        refreshJob?.join() // it may have looked before
        refresh()
    })

    fun runAction(service: Service, action: QuickAction, onResult: (String) -> Unit) {
        val base = _status.value[service.id]?.url
        if (base == null) {
            onResult("Service not reachable right now")
            return
        }
        viewModelScope.launch {
            onResult(Actions.run(action, base, service.apiKey))
            delay(1500)
            refresh()
        }
    }

    /** Reads the API keys of the [picked] services that are online, by their IDs. No other gets to see the login. */
    fun fetchKeys(user: String, pass: String, picked: Set<String>, onDone: (List<KeyFetcher.Result>) -> Unit) {
        viewModelScope.launch {
            val cfg = _config.value
            val st = _status.value
            val targets = cfg.services.filter { it.type in KeyFetcher.supported && it.id in picked }
            val read = targets.map { s ->
                async {
                    val base = st[s.id]?.takeIf { it.online }?.url
                    if (base == null) KeyFetcher.Result(s, null, "offline right now") else KeyFetcher.fetch(s, base, user.trim(), pass)
                }
            }.awaitAll()
            val results = askProwlarr(cfg, st, read)
            val found = results.mapNotNull { r -> r.key?.let { r.service.id to it } }.toMap()
            if (found.isNotEmpty()) {
                val c = _config.value
                update(c.copy(services = c.services.map { s -> found[s.id]?.let { s.copy(apiKey = it) } ?: s }))
                refresh()
            }
            onDone(results)
        }
    }

    /** Fills in the keys that are still missing: Prowlarr knows those of the Sonarr and Radarr instances it syncs to. */
    private suspend fun askProwlarr(cfg: Config, st: Map<String, ServiceStatus>, results: List<KeyFetcher.Result>): List<KeyFetcher.Result> {
        val missing = results.filter { it.key == null && it.service.type in setOf(ServiceType.SONARR, ServiceType.RADARR) }
        if (missing.isEmpty()) return results
        val fresh = results.associate { it.service.id to it.key }
        val prowlarr = cfg.services.firstOrNull { it.type == ServiceType.PROWLARR && KeyFetcher.usable(fresh[it.id] ?: it.apiKey) && st[it.id]?.online == true }
        val base = prowlarr?.let { st[it.id]?.url } ?: return results
        val known =
            withContext(Dispatchers.IO) { runCatching { KeyFetcher.fromProwlarr(base, fresh[prowlarr.id] ?: prowlarr.apiKey) }.getOrDefault(emptyMap()) }
        return results.map { r ->
            val key = if (r in missing) known[KeyFetcher.matchKey(r.service)] else null
            if (key == null) r else r.copy(key = key, message = "key saved (from Prowlarr)")
        }
    }

    fun exportBackup(password: String): String = Backup.export(_config.value, password)

    fun importBackup(text: String, password: String): String? = try {
        update(Backup.import(text, password))
        refresh()
        null
    } catch (e: Exception) { // A wrong password and a damaged file come as many types. skipcq: KT-W1009
        e.message ?: "Couldn't read the backup"
    }

    /** Removes all that Argus keeps on this phone, and has the agents that can be reached forget the phone. */
    fun eraseSetup() {
        val app = getApplication<Application>()
        val logins = _config.value.services.filter { Pin.split(it.apiKey).second != null }.mapNotNull { a -> _status.value[a.id]?.url?.let { it to a.apiKey } }
        viewModelScope.launch(Dispatchers.IO) {
            logins.forEach { (base, login) -> Agent.attempt("signing out") { StatusChecker.delete("$base/v1/me", Agent.auth(login)) } }
        }
        viewModelScope.launch {
            // What is on its way would bring some of it back.
            refreshJob?.cancelAndJoin()
            _refreshing.value = false
            Sessions.closeAll(app)
            BrowserTabs.erase(app)
            withContext(Dispatchers.IO) {
                History.erase(app)
                store.erase()
            }
            catalogs = emptyMap()
            told.clear()
            pasts.clear()
            loads.clear()
            _status.value = emptyMap()
            _sshReachable.value = emptyMap()
            _now.value = NowData()
            _uptime.value = emptyMap()
            _reports.value = emptyMap()
            _fixes.value = emptyMap()
            _efforts.value = emptyMap()
            _runs.value = emptyMap()
            _rewind.value = null
            _away.value = null
            _alerts.value = store.alertsEnabled
            _updateCheck.value = store.updateCheck
            _pauses.value = store.pauses
            _networks.value = store.keyHomes to store.keyStrangers
            KeyRoad.answered()
            guard.want(false)
            update(Config.empty())
        }
    }

    /** Opens an SSH shell with this phone's own key or the login that is saved. Without either the terminal asks. */
    fun openTerminal(target: SshTarget) {
        viewModelScope.launch {
            val app = getApplication<Application>()
            val cfg = _config.value
            val host = cfg.host(target.hostId)
            val address = host?.let { Resolver.pick(it, target.port, WifiInfo.currentSsid(app)).first }
            val pinned = cfg.ssh.firstOrNull { it.id == target.id }?.hostKey.orEmpty()
            val s = SshSession(
                Resolver.stripHost(address?.address.orEmpty()),
                target.port,
                target.username,
                if (target.savePassword) target.password else "",
                target.privateKey,
                pinnedKey = pinned,
                onPinKey = { key -> changeTerminal(target.id) { if (it.hostKey.isBlank()) it.copy(hostKey = key) else it } },
                phoneKey = withContext(Dispatchers.IO) { store.phoneKey() },
                onPhoneKey = { works ->
                    if (works !=
                        (target.id in store.keyed)
                    ) {
                        store.keyed = if (works) store.keyed + target.id else store.keyed - target.id
                    }
                },
            )
            Sessions.add(app, target.id, target.name, "${target.username} via ${address?.label ?: "?"}", s)
            s.connect()
        }
    }

    private fun changeTerminal(id: String, change: (SshTarget) -> SshTarget) {
        viewModelScope.launch { _config.value.let { c -> update(c.copy(ssh = c.ssh.map { if (it.id == id) change(it) else it })) } }
    }

    /** Gives [session] the password it asked for, and saves it if it was right and that is wanted. */
    fun answerPassword(session: SshSession, target: String, password: String, remember: Boolean) = session.answer(password) {
        changeTerminal(target) { it.copy(savePassword = remember, password = if (remember) password else "") }
    }

    /** Whether to offer that this terminal opens with the phone's own key from now on. */
    fun offersKey(target: String): Boolean = store.isEncrypted && target !in store.unkeyed

    fun declineKey(target: String) {
        store.unkeyed += target
    }

    /** Has the server of [session] let the phone's own key in, and tells [onDone] what went wrong, or null. */
    fun addPhoneKey(session: SshSession, onDone: (String?) -> Unit) {
        viewModelScope.launch { onDone(withContext(Dispatchers.IO) { session.addPhoneKey(phoneName(getApplication())) }) }
    }

    /** What to add to authorized_keys by hand. */
    fun phoneKeyLine(): String = store.phoneKey()?.line(phoneName(getApplication())).orEmpty()

    private companion object {
        const val LOAD_MILLIS = 10 * 60_000L

        /** A network that has just come up doesn't carry anything at once. */
        const val SETTLE_MILLIS = 800L
        const val VPN_MILLIS = 8_000L

        /** For how long it is said that something was started again. */
        const val SAID_MILLIS = 4_500L
    }
}
