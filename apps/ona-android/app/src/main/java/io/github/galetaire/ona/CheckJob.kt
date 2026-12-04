package io.github.galetaire.ona

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.util.Log
import org.json.JSONObject
import kotlin.concurrent.thread

/**
 * Checks for new mail every 15 minutes (Android's shortest period), even
 * when Ona isn't open: the engine reads your relays and shows what's new as
 * a notification. Battery-friendly, and late by up to 15 minutes.
 */
class CheckJob : JobService() {
    @Volatile private var stopped = false

    override fun onStartJob(params: JobParameters): Boolean {
        stopped = false
        thread(name = "ona-check") {
            try {
                check(this)
            } catch (e: Exception) {
                Log.w("ona", "The mail check failed: ${e.message}")
            }
            jobFinished(params, false)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        stopped = true
        return true
    }

    private fun check(context: Context) {
        val r = Engine.acquire(context)
        try {
            Engine.call(r, "POST", "/api/inbox/refresh", "{}")
            // Wait for the refresh: Clau opens each new message
            val deadline = System.currentTimeMillis() + 4 * 60_000
            var status: JSONObject
            do {
                Thread.sleep(2_000)
                status = JSONObject(Engine.call(r, "GET", "/api/inbox").second)
            } while (status.optBoolean("refreshing") && !stopped && System.currentTimeMillis() < deadline)
            notifyNew(context, status)
        } finally {
            Engine.release()
        }
    }

    companion object {
        private const val JOB = 1
        private const val CHANNEL = "mail"

        fun schedule(context: Context) {
            val jobs = context.getSystemService(JobScheduler::class.java)
            if (jobs.getPendingJob(JOB) != null) return
            jobs.schedule(
                JobInfo.Builder(JOB, ComponentName(context, CheckJob::class.java))
                    .setPeriodic(15 * 60_000L)
                    .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                    .setPersisted(true)
                    .build()
            )
        }

        /** One notification per sender with new mail since the last check. */
        fun notifyNew(context: Context, status: JSONObject) {
            if (!status.optBoolean("connected")) return
            val me = status.optString("pubkey")
            val prefs = context.getSharedPreferences("ona", Context.MODE_PRIVATE)
            val seen = prefs.getLong("notifiedUpTo", 0)
            val messages = status.optJSONArray("messages") ?: return
            val marks = status.optJSONObject("marks")
            val known = status.optJSONObject("known")
            val blocked = status.optJSONObject("blocked")
            val contacts = status.optJSONObject("contacts")
            var newest = seen
            val fresh = mutableListOf<JSONObject>()
            for (i in 0 until messages.length()) {
                val m = messages.getJSONObject(i)
                val at = m.optLong("createdAt")
                newest = maxOf(newest, at)
                val from = m.optString("from")
                val mark = marks?.optJSONObject(m.optString("id"))
                if (at <= seen || from == me || blocked?.optBoolean(from) == true) continue
                if (mark != null && (mark.optBoolean("read") || mark.optString("folder").isNotEmpty())) continue
                fresh += m
            }
            prefs.edit().putLong("notifiedUpTo", newest).apply()
            // The first check only sets the mark: old mail isn't news
            if (seen == 0L || fresh.isEmpty()) return

            val nm = context.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "New mail", NotificationManager.IMPORTANCE_DEFAULT))
            val open = PendingIntent.getActivity(context, 0,
                Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_IMMUTABLE)
            for ((from, list) in fresh.groupBy { it.optString("from") }) {
                val name = contacts?.optString(from)?.takeIf { it.isNotEmpty() } ?: Npub.short(from)
                val request = known?.optBoolean(from) != true
                val last = list.maxBy { it.optLong("createdAt") }
                val subject = last.optString("subject").ifEmpty { last.optString("content").take(80).ifEmpty { "A file" } }
                val title = if (request) "Request from $name" else name
                val text = if (list.size == 1) subject else "${list.size} new messages: $subject"
                nm.notify(from.hashCode(), Notification.Builder(context, CHANNEL)
                    .setSmallIcon(R.drawable.ic_notification)
                    .setColor(context.getColor(R.color.orange))
                    .setContentTitle(title)
                    .setContentText(text)
                    .setContentIntent(open)
                    .setAutoCancel(true)
                    // On the lock screen: only that there's mail
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setPublicVersion(Notification.Builder(context, CHANNEL)
                        .setSmallIcon(R.drawable.ic_notification)
                        .setColor(context.getColor(R.color.orange))
                        .setContentTitle("New mail")
                        .build())
                    .build())
            }
        }
    }
}
