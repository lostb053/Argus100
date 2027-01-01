package com.lostb053.argus.alerts

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.lostb053.argus.MainActivity
import com.lostb053.argus.R
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.History
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.Store
import com.lostb053.argus.net.Updates
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.AgentCatalog
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Fix
import com.lostb053.argus.net.agent.FixKind
import com.lostb053.argus.net.agent.Fixes
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.net.network.WifiInfo
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.net.services.StatusChecker
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import java.io.IOException
import java.util.concurrent.TimeUnit

/** Checks the services in the background, records uptime, and (if alerts are on) notifies when one goes down or comes back. See [backgroundMinutes]. */
class AlertWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {
    override suspend fun doWork(): Result = coroutineScope {
        val store = Store(applicationContext)
        announceUpdate(store)
        val cfg = store.load()
        if (!store.alertsEnabled && !cfg.watchedByPhone()) return@coroutineScope Result.success()
        val ssid = WifiInfo.currentSsid(applicationContext)
        suspend fun checkAll(ids: Collection<String>): Map<String, ServiceStatus> = cfg.services.filter { it.id in ids }.map { s ->
            async { s.id to StatusChecker.check(s, cfg.host(s.hostId), ssid, withDetails = false) }
        }.awaitAll().toMap()

        // Whatever looks down is checked again, so that a single dropped packet doesn't alert. With everything silent it is
        // more likely the connection, such as a VPN that is still starting, so that is given more time.
        var all = checkAll(cfg.services.map { it.id })
        for (wait in listOf(15_000L, 45_000L)) {
            val down = all.filterValues { !it.online }.keys
            if (down.isEmpty() || wait > 15_000 && down.size < all.size) break
            delay(wait)
            all = all + checkAll(down)
        }
        val away = withContext(Dispatchers.IO) { WifiInfo.lookAround(applicationContext, store, cfg, all) }
        // What can't be seen from here says nothing about how it is.
        val status = Away.hide(away, cfg, all).filterValues { !it.hidden }
        val now = status.mapValues { it.value.online }

        // Away from home, silence from everything is the connection. On a network that worked before, it is an outage.
        if (now.isEmpty() || away != null && now.values.none { it }) return@coroutineScope Result.success()
        History.record(applicationContext, now)
        if (!store.alertsEnabled) {
            store.saveStates(store.lastStates() + now)
            return@coroutineScope Result.success()
        }
        speak(store, cfg, now, Said(cfg, AgentServices.fromCache(store.agentCache), readAgents(cfg, status), now))
        Result.success()
    }

    /** Says what is new, each thing in a notification of its own. */
    private fun speak(store: Store, cfg: Config, now: Map<String, Boolean>, agents: Said) {
        val names = cfg.services.associate { it.id to it.name }
        // Those of the agents, too.
        val paused =
            AgentServices.merge(cfg, agents.catalogs).config.services
                .filter { Pauses.covers(store.pauses, it, System.currentTimeMillis()) }
                .map { it.id }
                .toSet()
        val services = Rounds.services(store.lastStates(), now, paused + agents.covered, names.keys)
        val before = store.lastProblems()
        val problems = Rounds.problems(before, agents.said(paused))
        // What is neither so any more nor over, such as that an agent answers which is down now.
        (before.keys - problems.open.keys - problems.over.keys).forEach { NotificationManagerCompat.from(applicationContext).cancel(numberOf(it)) }
        store.saveStates(services.states)
        store.saveProblems(problems.open)

        val online = "${now.count { it.value }} of ${now.size} services online"
        if (services.down.size > 1 && now.values.none { it }) {
            // That one of them came back before is no longer so.
            services.down.forEach { NotificationManagerCompat.from(applicationContext).cancel(numberOf(it)) }
            say(applicationContext, EVERYTHING, "Nothing answers", "All of them went silent at once: ${services.down.mapNotNull { names[it] }.joinToString()}")
        } else {
            services.down.forEach { id -> say(applicationContext, id, "${names[id]} is down", online, agents.fixes["${Eye.SERVICE}:$id"]) }
        }
        if (now.values.any { it }) NotificationManagerCompat.from(applicationContext).cancel(numberOf(EVERYTHING))
        services.back.forEach { id -> say(applicationContext, id, "${names[id]} is back up", online) }
        problems.fresh.forEach { (key, text) ->
            say(
                applicationContext,
                key,
                text.replaceFirstChar { it.uppercase() },
                "Found by ${agents.nameOf(key)}",
                agents.fixes.values.firstOrNull { it.id == key },
            )
        }
        problems.over.forEach { (key, text) -> say(applicationContext, key, "Over: $text", "Found by ${agents.nameOf(key)}") }
    }

    /** What the agents said this time, by their ID, and what they can start again. Null for one that couldn't be read. */
    private data class Said(val cfg: Config, val catalogs: Map<String, AgentCatalog>, val reports: Map<String, Report?>, val up: Map<String, Boolean>) {
        /** By the key of its feather, and only from agents that let this phone do it. */
        val fixes: Map<String, Fix> = Fixes.all(cfg, catalogs, reports.mapNotNull { (id, r) -> r?.let { id to it } }.toMap())
            .filterValues { f -> f.kind != FixKind.BUSY && cfg.services.any { it.id == f.agent && it.pairing.isNotBlank() } }

        private fun twins(agent: String): Map<String, String> = catalogs[agent]?.let { AgentServices.twins(cfg, it) }.orEmpty()

        /** The phone's services that an agent says enough about. */
        val covered: Set<String> = reports.flatMap { (id, r) ->
            val keys = r?.let(Rounds::covered).orEmpty()
            twins(id).filterValues { "${Eye.SERVICE}:$it" in keys }.keys
        }.toSet()

        /** All agents that this phone has a token for, but for those that are [paused]. */
        fun said(paused: Set<String>): Map<String, Rounds.Said> =
            cfg.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() }.associate { s ->
                // Services also set up on the phone have their own check.
                val report = reports[s.id].takeIf { s.id !in paused }
                val here = paused.filter { it.startsWith("${s.id}:") }.map { "${Eye.SERVICE}:${it.substringAfter(':')}" }
                s.id to
                    Rounds.Said(
                        s.name,
                        report?.copy(paused = report.paused + here),
                        twins(s.id).values.map { "${Eye.SERVICE}:$it" }.toSet(),
                        reachable = up[s.id] == true && s.id !in paused,
                    )
            }

        fun nameOf(key: String): String = cfg.services.firstOrNull { key.startsWith("${it.id}/") }?.name ?: "the agent"
    }

    private suspend fun readAgents(cfg: Config, status: Map<String, ServiceStatus>): Map<String, Report?> =
        cfg.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() && status[it.id]?.online == true }.associate { s ->
            s.id to status[s.id]?.url?.let { base -> withContext(Dispatchers.IO) { Agent.attempt("reading problems") { Agent.fetch(base, s.apiKey) } } }
        }

    /** Once a day, if switched on. */
    private suspend fun announceUpdate(store: Store) {
        val now = System.currentTimeMillis()
        if (!store.updateCheck || now - store.updateCheckedAt < TimeUnit.DAYS.toMillis(1)) return
        val latest = try {
            Updates.latest()
        } catch (e: IOException) {
            android.util.Log.i("Argus", "looking for an update", e) // the next round tries again
            return
        }
        store.updateCheckedAt = now
        if (latest == store.updateAnnounced || !Updates.isNewer(Updates.installedVersion(applicationContext), latest)) return
        store.updateAnnounced = latest
        notify(applicationContext, 5, "Argus $latest is out", "Install it under Settings, About")
    }

    companion object {
        private const val WORK = "argus-alerts"
        private const val CHANNEL = "status"

        /** Runs every [minutes] from now on, or not at all when null. */
        fun schedule(ctx: Context, minutes: Long?) {
            val wm = WorkManager.getInstance(ctx)
            if (minutes == null) {
                wm.cancelUniqueWork(WORK)
                return
            }
            val req = PeriodicWorkRequestBuilder<AlertWorker>(minutes, TimeUnit.MINUTES)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
            wm.enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.UPDATE, req)
        }

        private const val GROUP = "problems"
        private const val SUMMARY = 3
        private const val EVERYTHING = "everything"

        /** The number of the notification about [key]. Those of the other alerts, and of FixWorker, are lower. */
        private fun numberOf(key: String): Int = 1_000_000 + (key.hashCode() and 0xFFFFF)

        /** One notification for each thing: that it is over takes the place of what was wrong. Several are folded into one. */
        private fun say(ctx: Context, key: String, title: String, text: String, fix: Fix? = null) {
            notify(ctx, numberOf(key), title, text, FixWorker.labels(listOfNotNull(fix)), GROUP)
            show(
                ctx,
                SUMMARY,
                builder(ctx, "Argus", "Several things changed").setGroup(GROUP).setGroupSummary(true)
                    .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN).setAutoCancel(true).build(),
            )
        }

        /** As many buttons as Android shows in a notification. */
        private const val BUTTONS = 3

        /** With [fixes] there is a button for each, which starts it again. */
        fun notify(ctx: Context, id: Int, title: String, text: String, fixes: List<Pair<String, Fix>> = emptyList(), group: String? = null) {
            val b = builder(ctx, title, text).setGroup(group).setAutoCancel(true).setStyle(NotificationCompat.BigTextStyle().bigText(text))
            fixes.take(BUTTONS).forEach { (label, fix) -> b.addAction(FixWorker.button(ctx, label, fix, id.takeIf { fixes.size == 1 })) }
            show(ctx, id, b.build())
        }

        /** Tapping it opens the app. */
        fun builder(ctx: Context, title: String, text: String): NotificationCompat.Builder {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "Service status", NotificationManager.IMPORTANCE_DEFAULT))
            val open = PendingIntent.getActivity(ctx, 0, Intent(ctx, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
            return NotificationCompat.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(title)
                .setContentText(text)
                .setContentIntent(open)
        }

        /** Shows it if the user lets the app do that. */
        fun show(ctx: Context, id: Int, n: Notification) {
            if (ContextCompat.checkSelfPermission(ctx, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
                android.os.Build.VERSION.SDK_INT >= 33
            ) {
                return
            }
            NotificationManagerCompat.from(ctx).notify(id, n)
        }
    }
}
