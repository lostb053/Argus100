package com.lostb053.argus.net.services

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.ServiceType
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale

/** One line of the "Now" strip. */
@androidx.compose.runtime.Immutable
data class NowItem(val title: String, val subtitle: String, val progress: Float? = null, val tag: String = "", val serviceId: String, val sortKey: Long = 0)

@androidx.compose.runtime.Immutable
data class NowData(
    val downloads: List<NowItem> = emptyList(),
    val streams: List<NowItem> = emptyList(),
    val upcoming: List<NowItem> = emptyList(),
    /** Services of a supported type that are missing an API key. */
    val needsKey: List<String> = emptyList(),
    /** True when at least one Sonarr/Radarr with a key answered, so an empty "Coming up" really means nothing is scheduled. */
    val calendarChecked: Boolean = false,
) {
    val isEmpty get() = downloads.isEmpty() && streams.isEmpty() && upcoming.isEmpty() && !calendarChecked
}

object Activity {
    private const val TITLE = "title"

    suspend fun fetch(cfg: Config, status: Map<String, ServiceStatus>): NowData = withContext(Dispatchers.IO) {
        val relevant = setOf(ServiceType.SABNZBD, ServiceType.SONARR, ServiceType.RADARR, ServiceType.JELLYFIN)
        val needsKey = cfg.services.filter { it.type in relevant && !KeyFetcher.usable(it.apiKey) }.map { it.name }
        val live = cfg.services.filter { it.type in relevant && KeyFetcher.usable(it.apiKey) && status[it.id]?.online == true }
        coroutineScope {
            val jobs = live.map { s ->
                async {
                    val base = status[s.id]?.url ?: return@async Triple(emptyList<NowItem>(), emptyList<NowItem>(), emptyList<NowItem>())
                    try {
                        when (s.type) {
                            ServiceType.SABNZBD -> Triple(sab(base, s.apiKey.trim(), s.id), emptyList(), emptyList())
                            ServiceType.JELLYFIN -> Triple(emptyList(), jellyfin(base, s.apiKey.trim(), s.id), emptyList())
                            ServiceType.SONARR -> Triple(emptyList(), emptyList(), sonarr(base, s.apiKey.trim(), s.id))
                            ServiceType.RADARR -> Triple(emptyList(), emptyList(), radarr(base, s.apiKey.trim(), s.id))
                            else -> Triple(emptyList(), emptyList(), emptyList())
                        }
                    } catch (_: Exception) {
                        Triple(emptyList(), emptyList(), emptyList())
                    }
                }
            }.awaitAll()
            NowData(
                downloads = jobs.flatMap { it.first }.take(4),
                streams = jobs.flatMap { it.second },
                upcoming = jobs.flatMap { it.third }.sortedBy { it.sortKey }.take(6),
                needsKey = needsKey,
                calendarChecked = live.any { it.type == ServiceType.SONARR || it.type == ServiceType.RADARR },
            )
        }
    }

    private fun sab(base: String, key: String, id: String): List<NowItem> {
        val q = JSONObject(StatusChecker.get("$base/api?mode=queue&output=json&limit=4&apikey=$key") ?: return emptyList())
            .optJSONObject("queue") ?: return emptyList()
        val slots = q.optJSONArray("slots") ?: return emptyList()
        val speed = q.optString("speed").trim().ifBlank { "0 " } + "B/s"
        val paused = q.optString("status").equals("Paused", true)
        return (0 until slots.length()).map { i ->
            val o = slots.getJSONObject(i)
            val pct = o.optString("percentage").toFloatOrNull()?.div(100f)
            NowItem(
                title = o.optString("filename"),
                subtitle = listOf(o.optString("sizeleft") + " left", if (paused) "paused" else o.optString("timeleft"), if (i == 0 && !paused) speed else "")
                    .filter { it.isNotBlank() }.joinToString(" · "),
                progress = pct,
                tag = "SAB",
                serviceId = id,
            )
        }
    }

    private fun jellyfin(base: String, key: String, id: String): List<NowItem> {
        val h = mapOf("Authorization" to KeyFetcher.jellyfinAuth(key))
        val a = JSONArray(StatusChecker.get("$base/Sessions?activeWithinSeconds=960", h) ?: return emptyList())
        return (0 until a.length()).mapNotNull { i ->
            val s = a.getJSONObject(i)
            val item = s.optJSONObject("NowPlayingItem") ?: return@mapNotNull null
            val ps = s.optJSONObject("PlayState")
            val pos = ps?.optLong("PositionTicks") ?: 0
            val len = item.optLong("RunTimeTicks")
            val series = item.optString("SeriesName")
            val title = if (series.isNotBlank()) {
                val se = "S%02dE%02d".format(item.optInt("ParentIndexNumber"), item.optInt("IndexNumber"))
                "$series $se"
            } else {
                item.optString("Name")
            }
            val method = ps?.optString("PlayMethod").orEmpty().let {
                if (it == "Transcode") {
                    "transcoding"
                } else if (it.isNotBlank()) {
                    "direct"
                } else {
                    ""
                }
            }
            NowItem(
                title = title,
                subtitle = listOf(s.optString("UserName"), s.optString("DeviceName"), if (ps?.optBoolean("IsPaused") == true) "paused" else method)
                    .filter { it.isNotBlank() }.joinToString(" · "),
                progress = if (len > 0) (pos.toFloat() / len).coerceIn(0f, 1f) else null,
                tag = "Jellyfin",
                serviceId = id,
            )
        }
    }

    private fun window(): Pair<String, String> {
        val today = LocalDate.now()
        return today.toString() to today.plusDays(8).toString()
    }

    private fun whenText(at: Instant): String {
        val d = at.atZone(ZoneId.systemDefault()).toLocalDate()
        val days = ChronoUnit.DAYS.between(LocalDate.now(), d)
        return when (days) {
            0L -> "Today"
            1L -> "Tomorrow"
            else -> d.format(DateTimeFormatter.ofPattern("EEE d", Locale.getDefault()))
        }
    }

    private fun sonarr(base: String, key: String, id: String): List<NowItem> {
        val (from, to) = window()
        val a = JSONArray(StatusChecker.get("$base/api/v3/calendar?start=$from&end=$to&includeSeries=true", mapOf("X-Api-Key" to key)) ?: return emptyList())
        val now = Instant.now().minus(6, ChronoUnit.HOURS)
        return (0 until a.length()).mapNotNull { i ->
            val e = a.getJSONObject(i)
            val at = e.optString("airDateUtc").takeIf { it.isNotBlank() }?.let { runCatching { Instant.parse(it) }.getOrNull() } ?: return@mapNotNull null
            if (at.isBefore(now) || e.optBoolean("hasFile")) return@mapNotNull null
            val series = e.optJSONObject("series")?.optString(TITLE).orEmpty()
            NowItem(
                title = series.ifBlank { e.optString(TITLE) },
                subtitle = "S%02dE%02d · %s".format(e.optInt("seasonNumber"), e.optInt("episodeNumber"), e.optString(TITLE)),
                tag = whenText(at),
                serviceId = id,
                sortKey = at.toEpochMilli(),
            )
        }
    }

    private fun radarr(base: String, key: String, id: String): List<NowItem> {
        val (from, to) = window()
        val a = JSONArray(StatusChecker.get("$base/api/v3/calendar?start=$from&end=$to", mapOf("X-Api-Key" to key)) ?: return emptyList())
        val start = Instant.now().minus(1, ChronoUnit.DAYS)
        val end = Instant.now().plus(8, ChronoUnit.DAYS)
        return (0 until a.length()).mapNotNull { i ->
            val m = a.getJSONObject(i)
            if (m.optBoolean("hasFile")) return@mapNotNull null
            val (kind, at) = listOf("digitalRelease" to "digital", "physicalRelease" to "disc", "inCinemas" to "cinema")
                .mapNotNull { (f, label) -> m.optString(f).takeIf { it.isNotBlank() }?.let { s -> runCatching { label to Instant.parse(s) }.getOrNull() } }
                .firstOrNull { it.second.isAfter(start) && it.second.isBefore(end) } ?: return@mapNotNull null
            NowItem(
                title = m.optString(TITLE),
                subtitle = "${m.optInt("year")} · $kind release",
                tag = whenText(at),
                serviceId = id,
                sortKey = at.toEpochMilli(),
            )
        }
    }
}
