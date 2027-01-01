package com.lostb053.argus.ssh

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import com.lostb053.argus.MainActivity
import com.lostb053.argus.R

/** Keeps the app process alive while SSH sessions are open, so they don't drop in the background. */
class KeepAliveService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            Sessions.closeAll(this)
            stopSelf()
            return START_NOT_STICKY
        }
        val n = Sessions.tabs.value.size
        if (n == 0) {
            stopSelf()
            return START_NOT_STICKY
        }
        val type = if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0
        ServiceCompat.startForeground(this, 42, notification(n), type)
        return START_NOT_STICKY
    }

    private fun notification(n: Int): Notification {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "SSH sessions", NotificationManager.IMPORTANCE_LOW))
        val open = PendingIntent.getActivity(
            this,
            1,
            Intent(this, MainActivity::class.java).putExtra("screen", "terminals"),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val stop = PendingIntent.getService(this, 2, Intent(this, KeepAliveService::class.java).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE)
        return NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(if (n == 1) "1 SSH session open" else "$n SSH sessions open")
            .setContentText(Sessions.tabs.value.joinToString { it.title })
            .setOngoing(true)
            .setContentIntent(open)
            .addAction(0, "Disconnect all", stop)
            .build()
    }

    companion object {
        private const val CHANNEL = "ssh"
        private const val ACTION_STOP = "stop"

        fun sync(ctx: Context) {
            val i = Intent(ctx, KeepAliveService::class.java)
            if (Sessions.tabs.value.isEmpty()) {
                ctx.stopService(i)
            } else {
                try {
                    ContextCompat.startForegroundService(ctx, i)
                } catch (_: Exception) {}
            }
        }
    }
}
