package com.lostb053.argus.alerts

import android.Manifest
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
import com.lostb053.argus.net.AgentServices
import com.lostb053.argus.net.Away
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
        val wentDown = now.filter { (id, up) -> !up && before[id] != false }.keys.mapNotNull { names[it] }
        val cameBack = now.filter { (id, up) -> up && before[id] == false }.keys.mapNotNull { names[it] }
        store.saveStates(before.filterKeys { it in names } + now)
        if (wentDown.isNotEmpty()) notify(applicationContext, 1, "Down: ${wentDown.joinToString()}", "${now.count { it.value }}/${now.size} services online")
        if (cameBack.isNotEmpty()) notify(applicationContext, 2, "Back up: ${cameBack.joinToString()}", "${now.count { it.value }}/${now.size} services online")
        healthAlerts(store, cfg, status)
        Result.success()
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
    private suspend fun healthAlerts(store: Store, cfg: Config, status: Map<String, ServiceStatus>) {
        val agents = cfg.services.filter { it.type == ServiceType.AGENT && it.apiKey.isNotBlank() && status[it.id]?.online == true }
        if (agents.isEmpty()) return
        val problems = linkedMapOf<String, String>()
        val catalogs = AgentServices.fromCache(store.agentCache)
        var readAll = true
        agents.forEach { s ->
            val found = status[s.id]?.url?.let { withContext(Dispatchers.IO) { readProblems(it, s.apiKey) } }
            // Services also set up on the phone have had their own check above.
            val own = catalogs[s.id]?.let { AgentServices.twins(cfg, it).values.map { id -> "service:$id" } }.orEmpty()
            if (found == null) readAll = false else found.filterKeys { it !in own }.forEach { (k, v) -> problems["${s.id}/$k"] = v }
        }
        // An agent we couldn't read tells us nothing: keep the old state rather than announce everything as cleared.
        if (!readAll) return
        val before = store.lastHealth()
        val fresh = problems.filterKeys { it !in before }.values
        val cleared = before.count { it !in problems }
        store.saveHealth(problems.keys)
        if (fresh.isNotEmpty()) notify(applicationContext, 3, "Problem: ${fresh.joinToString()}", "${problems.size} open issue(s)")
        else if (cleared > 0 && problems.isEmpty()) notify(applicationContext, 4, "Everything back to normal", "No open issues")
    }

    private fun readProblems(base: String, token: String): Map<String, String>? =
        Agent.attempt("reading problems") { Agent.fetchProblems(base, token) }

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

        fun notify(ctx: Context, id: Int, title: String, text: String) {
            if (ContextCompat.checkSelfPermission(ctx, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
                android.os.Build.VERSION.SDK_INT >= 33) return
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "Service status", NotificationManager.IMPORTANCE_DEFAULT))
            val open = PendingIntent.getActivity(ctx, 0, Intent(ctx, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
            val n = NotificationCompat.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(title)
                .setContentText(text)
                .setContentIntent(open)
                .setAutoCancel(true)
                .build()
            NotificationManagerCompat.from(ctx).notify(id, n)
        }
    }
}
