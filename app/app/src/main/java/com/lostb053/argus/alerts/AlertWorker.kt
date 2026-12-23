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
import com.lostb053.argus.net.Agent
import com.lostb053.argus.net.AgentCatalog
import com.lostb053.argus.net.AgentServices
import com.lostb053.argus.net.Away
import com.lostb053.argus.net.Eye
import com.lostb053.argus.net.Fix
import com.lostb053.argus.net.Fixes
import com.lostb053.argus.net.Report
import com.lostb053.argus.net.Way
import com.lostb053.argus.data.Store
import com.lostb053.argus.net.ServiceStatus
import com.lostb053.argus.net.StatusChecker
import com.lostb053.argus.net.Updates
import com.lostb053.argus.net.WifiInfo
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
        suspend fun checkAll(ids: Collection<String>): Map<String, ServiceStatus> =
            cfg.services.filter { it.id in ids }.map { s ->
                async { s.id to StatusChecker.check(s, cfg.host(s.hostId), ssid, withDetails = false) }
            }.awaitAll().toMap()

        val first = checkAll(cfg.services.map { it.id })
        val down = first.filterValues { !it.online }.keys
        // Re-check anything that looks down once, so a single dropped packet doesn't alert.
        val all = if (down.isEmpty()) first else { delay(15_000); first + checkAll(down) }
        val away = withContext(Dispatchers.IO) { WifiInfo.lookAround(applicationContext, store, cfg, all) }
        // What can't be seen from here says nothing about how it is.
        val status = Away.hide(away, cfg, all).filterValues { !it.hidden }
        val now = status.mapValues { it.value.online }

        // If every service is unreachable, it is probably the connection: don't alert. With only agents set up there
        // is nothing to compare with, but then something is wrong unless the phone is away from home.
        if (now.values.none { it } && !(away == null && cfg.services.all { it.type == ServiceType.AGENT }))
            return@coroutineScope Result.success()
        History.record(applicationContext, now)
        val before = store.lastStates()
        if (!store.alertsEnabled) { store.saveStates(before + now); return@coroutineScope Result.success() }

        val names = cfg.services.associate { it.id to it.name }
        val wentDown = now.filter { (id, up) -> !up && before[id] != false }.keys
        val cameBack = now.filter { (id, up) -> up && before[id] == false }.keys
        fun named(ids: Set<String>) = ids.mapNotNull { names[it] }.joinToString()
        store.saveStates(before.filterKeys { it in names } + now)
        val agents = Said(cfg, AgentServices.fromCache(store.agentCache), readAgents(cfg, status))
        val fixes = wentDown.mapNotNull { agents.fixes["${Eye.SERVICE}:$it"] }
        if (wentDown.isNotEmpty()) notify(applicationContext, 1, "Down: ${named(wentDown)}", "${now.count { it.value }}/${now.size} services online", FixWorker.labels(fixes))
        if (cameBack.isNotEmpty()) notify(applicationContext, 2, "Back up: ${named(cameBack)}", "${now.count { it.value }}/${now.size} services online")
        healthAlerts(store, agents)
        Result.success()
    }

    /** What the agents said this time, by their ID, and what they can start again. Null for one that couldn't be read. */
    private data class Said(val cfg: Config, val catalogs: Map<String, AgentCatalog>, val reports: Map<String, Report?>) {
        /** By the key of its feather, and only from agents that let this phone do it. */
        val fixes: Map<String, Fix> = Fixes.all(cfg, catalogs, reports.mapNotNull { (id, r) -> r?.let { id to it } }.toMap())
            .filterValues { f -> f.way != Way.BUSY && cfg.services.any { it.id == f.agent && it.pairing.isNotBlank() } }
    }

    private suspend fun readAgents(cfg: Config, status: Map<String, ServiceStatus>): Map<String, Report?> =
        cfg.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() && status[it.id]?.online == true }.associate { s ->
            s.id to status[s.id]?.url?.let { base -> withContext(Dispatchers.IO) { Agent.attempt("reading problems") { Agent.fetch(base, s.apiKey) } } }
        }

    /** Once a day, if switched on. */
    private suspend fun announceUpdate(store: Store) {
        val now = System.currentTimeMillis()
        if (!store.updateCheck || now - store.updateCheckedAt < TimeUnit.DAYS.toMillis(1)) return
        val latest = try { Updates.latest() } catch (e: IOException) {
            android.util.Log.i("Argus", "looking for an update", e) // the next round tries again
            return
        }
        store.updateCheckedAt = now
        if (latest == store.updateAnnounced || !Updates.isNewer(Updates.installedVersion(applicationContext), latest)) return
        store.updateAnnounced = latest
        notify(applicationContext, 5, "Argus $latest is out", "Install it under Settings, About")
    }

    /** Notifies when an Argus Agent reports a new problem (a host, disk, drive, container or service in trouble) or one clears. */
    private fun healthAlerts(store: Store, agents: Said) {
        if (agents.reports.isEmpty()) return
        val problems = linkedMapOf<String, String>()
        agents.reports.forEach { (id, report) ->
            // An agent we couldn't read tells us nothing: keep the old state rather than announce everything as cleared.
            if (report == null) return
            // Services also set up on the phone have had their own check above.
            val own = agents.catalogs[id]?.let { AgentServices.twins(agents.cfg, it).values.map { s -> "${Eye.SERVICE}:$s" } }.orEmpty()
            report.problems.filter { it.key !in own }.forEach { problems["$id/${it.key}"] = it.text }
        }
        val before = store.lastHealth()
        val fresh = problems.filterKeys { it !in before }
        val cleared = before.count { it !in problems }
        store.saveHealth(problems.keys)
        val fixes = agents.fixes.values.filter { it.id in fresh }
        if (fresh.isNotEmpty()) notify(applicationContext, 3, "Problem: ${fresh.values.joinToString()}", "${problems.size} open issue(s)", FixWorker.labels(fixes))
        else if (cleared > 0 && problems.isEmpty()) notify(applicationContext, 4, "Everything back to normal", "No open issues")
    }

    companion object {
        private const val WORK = "argus-alerts"
        private const val CHANNEL = "status"

        /** Runs every [minutes] from now on, or not at all when null. */
        fun schedule(ctx: Context, minutes: Long?) {
            val wm = WorkManager.getInstance(ctx)
            if (minutes == null) { wm.cancelUniqueWork(WORK); return }
            val req = PeriodicWorkRequestBuilder<AlertWorker>(minutes, TimeUnit.MINUTES)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
            wm.enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.UPDATE, req)
        }

        /** As many buttons as Android shows in a notification. */
        private const val BUTTONS = 3

        /** With [fixes] there is a button for each, which starts it again. */
        fun notify(ctx: Context, id: Int, title: String, text: String, fixes: List<Pair<String, Fix>> = emptyList()) {
            val b = builder(ctx, title, text).setAutoCancel(true).setStyle(NotificationCompat.BigTextStyle().bigText(text))
            fixes.take(BUTTONS).forEach { (label, fix) -> b.addAction(FixWorker.button(ctx, label, fix, id.takeIf { fixes.size == 1 })) }
            show(ctx, id, b.build())
        }

        /** Tapping it opens the app. */
        fun builder(ctx: Context, title: String, text: String): NotificationCompat.Builder {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "Service status", NotificationManager.IMPORTANCE_DEFAULT))
            val open = PendingIntent.getActivity(ctx, 0, Intent(ctx, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
            return NotificationCompat.Builder(ctx, CHANNEL).setSmallIcon(R.drawable.ic_notification).setContentTitle(title).setContentText(text).setContentIntent(open)
        }

        /** Shows it if the user lets the app do that. */
        fun show(ctx: Context, id: Int, n: Notification) {
            if (ContextCompat.checkSelfPermission(ctx, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
                android.os.Build.VERSION.SDK_INT >= 33) return
            NotificationManagerCompat.from(ctx).notify(id, n)
        }
    }
}
