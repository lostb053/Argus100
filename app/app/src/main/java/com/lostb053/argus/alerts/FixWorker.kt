package com.lostb053.argus.alerts

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.work.CoroutineWorker
import androidx.work.Data
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.lostb053.argus.data.Store
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Fix
import com.lostb053.argus.net.agent.FixKind
import com.lostb053.argus.net.agent.Fixes
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.net.network.WifiInfo
import com.lostb053.argus.net.services.StatusChecker
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Has an agent start something again after a tap on the button in a notification, and says there how it went. */
class FixWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {
    override suspend fun doWork(): Result {
        val fix = inputData.toFix() ?: return Result.failure()
        val store = Store(applicationContext)
        val outcome = ask(store, fix)
        if (outcome.well) forget(store, fix)
        NotificationManagerCompat.from(applicationContext).cancel(going(fix))
        AlertWorker.notify(
            applicationContext,
            gone(fix),
            if (outcome.well) "${fix.name} is back" else "${fix.name} is still down",
            outcome.text,
            if (outcome.well) emptyList() else listOf("Try again" to fix),
        )
        return Result.success()
    }

    /** What Android shows up to version 11 for as long as this takes. */
    override suspend fun getForegroundInfo(): ForegroundInfo {
        val fix = inputData.toFix() ?: Fix("", "", "", FixKind.START)
        return ForegroundInfo(going(fix), starting(applicationContext, fix))
    }

    private suspend fun ask(store: Store, fix: Fix): Outcome {
        val cfg = store.load()
        val agent = cfg.services.firstOrNull { it.id == fix.agent } ?: return Outcome(false, "Its agent isn't set up on this phone any more.")
        val status = StatusChecker.check(agent, cfg.host(agent.hostId), WifiInfo.currentSsid(applicationContext), withDetails = false)
        val base = status.url?.takeIf { status.online } ?: return Outcome(false, "The agent can't be reached from here. Away from home, that takes the VPN.")
        return withContext(Dispatchers.IO) { Fixes.ask(base, agent, fix.key) }
    }

    /** That it is back has been said, so the next round doesn't say it again. */
    private fun forget(store: Store, fix: Fix) {
        store.saveProblems(store.lastProblems() - fix.id)
        val catalog = AgentServices.fromCache(store.agentCache)[fix.agent] ?: return
        val mine = AgentServices.twins(store.load(), catalog).filterValues { "${Eye.SERVICE}:$it" == fix.key }.keys
        if (mine.isNotEmpty()) store.saveStates(store.lastStates() + mine.associateWith { true })
    }

    companion object {
        private const val AGENT = "agent"
        private const val KEY = "key"
        private const val NAME = "name"
        private const val WAY = "way"
        private const val FROM = "from"

        /** It has given up long before. */
        private const val AT_MOST_MILLIS = 150_000L

        // Each has a notification for as long as it takes, and one for how it went. Those of the other alerts have low numbers.
        private fun going(fix: Fix): Int = 1_000 + ((fix.id.hashCode() and 0xFFFF) shl 1)
        private fun gone(fix: Fix): Int = going(fix) + 1

        /** A button that starts what [fix] is about, once the phone is unlocked. It takes away the notification [from] that it is the only one of. */
        fun button(ctx: Context, label: String, fix: Fix, from: Int?): NotificationCompat.Action {
            val tap = Intent(ctx, FixReceiver::class.java).setAction(fix.id)
                .putExtra(AGENT, fix.agent).putExtra(KEY, fix.key).putExtra(NAME, fix.name).putExtra(WAY, fix.kind.name).putExtra(FROM, from ?: 0)
            val pending = PendingIntent.getBroadcast(ctx, from ?: 0, tap, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            return NotificationCompat.Action.Builder(0, label, pending).setAuthenticationRequired(true).build()
        }

        /** What the button does. */
        fun tapped(ctx: Context, tap: Intent) {
            fun text(name: String) = tap.getStringExtra(name).orEmpty()
            val data = workDataOf(AGENT to text(AGENT), KEY to text(KEY), NAME to text(NAME), WAY to text(WAY))
            val fix = data.toFix() ?: return
            NotificationManagerCompat.from(ctx).apply {
                cancel(tap.getIntExtra(FROM, 0))
                cancel(gone(fix))
            }
            AlertWorker.show(ctx, going(fix), starting(ctx, fix))
            val work = OneTimeWorkRequestBuilder<FixWorker>().setInputData(data).setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST).build()
            WorkManager.getInstance(ctx).enqueueUniqueWork("fix ${fix.id}", ExistingWorkPolicy.KEEP, work)
        }

        /** What the buttons for these say: which one is meant goes without saying when there is only one. */
        fun labels(fixes: List<Fix>): List<Pair<String, Fix>> = fixes.map { f ->
            (if (fixes.size == 1) "Restart" else "Restart ${f.name}") to f
        }

        private fun starting(ctx: Context, fix: Fix) = AlertWorker.builder(ctx, "Starting ${fix.name}…", "This can take a minute.")
            .setOngoing(true).setSilent(true).setProgress(0, 0, true).setTimeoutAfter(AT_MOST_MILLIS).build()

        private fun Data.toFix(): Fix? {
            val kind = FixKind.from(getString(WAY).orEmpty()) ?: return null
            return Fix(getString(AGENT) ?: return null, getString(KEY) ?: return null, getString(NAME).orEmpty(), kind)
        }
    }
}

/** Gets the taps on the buttons of [FixWorker]. */
class FixReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) = FixWorker.tapped(context, intent)
}
