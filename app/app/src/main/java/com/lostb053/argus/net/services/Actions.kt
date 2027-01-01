package com.lostb053.argus.net.services

import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.Credentials
import org.json.JSONObject

/** An action on a service's detail sheet. One that switches something off for good [asks] first, and says there what that means. */
data class QuickAction(val label: String, val needsKey: Boolean = true, val asks: String? = null, val run: (base: String, key: String) -> String)

object Actions {
    fun forService(s: Service): List<QuickAction> = when (s.type) {
        ServiceType.SABNZBD -> listOf(
            QuickAction("Pause downloads", asks = "Nothing is downloaded until you resume it.") { b, k -> sab(b, k, "pause") },
            QuickAction("Resume downloads") { b, k -> sab(b, k, "resume") },
        )
        ServiceType.ADGUARD -> listOf(
            QuickAction("Pause 10 minutes") { b, k -> adguard(b, k, false, minutes = 10) },
            QuickAction("Protection on") { b, k -> adguard(b, k, true) },
            QuickAction("Protection off", asks = "AdGuard blocks nothing until you turn protection on again. To pause it, there is Pause 10 minutes.") { b, k ->
                adguard(b, k, false)
            },
        )
        ServiceType.SONARR -> listOf(
            QuickAction("Search missing episodes") { b, k -> arrCommand(b, k, "v3", "MissingEpisodeSearch") },
            QuickAction("RSS sync") { b, k -> arrCommand(b, k, "v3", "RssSync") },
            QuickAction("Refresh all series") { b, k -> arrCommand(b, k, "v3", "RefreshSeries") },
        )
        ServiceType.RADARR -> listOf(
            QuickAction("Search missing movies") { b, k -> arrCommand(b, k, "v3", "MissingMoviesSearch") },
            QuickAction("RSS sync") { b, k -> arrCommand(b, k, "v3", "RssSync") },
            QuickAction("Refresh all movies") { b, k -> arrCommand(b, k, "v3", "RefreshMovie") },
        )
        ServiceType.PROWLARR -> listOf(
            QuickAction("Test all indexers") { b, k ->
                val (code, _) = StatusChecker.post("$b/api/v1/indexer/testall", "{}", mapOf("X-Api-Key" to k))
                if (code in 200..299) "Indexer test finished" else failed(code)
            },
            QuickAction("Sync apps") { b, k -> arrCommand(b, k, "v1", "ApplicationIndexerSync") },
        )
        ServiceType.STATISTARR -> listOf(
            QuickAction("Sync now", needsKey = false) { b, _ ->
                val (code, body) = StatusChecker.post("$b/api/sync", "{}", mapOf("X-Statistarr" to "sync"))
                when {
                    code !in 200..299 -> failed(code)
                    body != null && JSONObject(body).optBoolean("started") -> "Sync started"
                    else -> "A sync is already running"
                }
            },
        )
        ServiceType.ARIA2 -> listOf(
            QuickAction("Pause all", needsKey = false, asks = "Nothing is downloaded until you resume it.") { b, k -> aria(b, k, "aria2.pauseAll") },
            QuickAction("Resume all", needsKey = false) { b, k -> aria(b, k, "aria2.unpauseAll") },
        )
        else -> emptyList()
    }

    suspend fun run(action: QuickAction, base: String, key: String): String = withContext(Dispatchers.IO) {
        if (action.needsKey && key.isBlank()) return@withContext "Add the API key in Settings first"
        try {
            action.run(base, key.trim())
        } catch (e: Exception) { // No connection, or an answer that isn't what it should be: both are shown. skipcq: KT-W1009
            "Failed: ${StatusChecker.words(e) ?: e.message ?: e.javaClass.simpleName}"
        }
    }

    private fun sab(base: String, key: String, mode: String): String {
        val r = StatusChecker.get("$base/api?mode=$mode&output=json&apikey=$key") ?: return "Failed"
        return if (JSONObject(r).optBoolean("status")) "Done" else "SAB refused: $r"
    }

    /** With [minutes], AdGuard switches itself back on by then. */
    private fun adguard(base: String, userPass: String, on: Boolean, minutes: Int = 0): String {
        val h =
            if (userPass.contains(":")) {
                mapOf("Authorization" to Credentials.basic(userPass.substringBefore(":"), userPass.substringAfter(":")))
            } else {
                emptyMap()
            }
        val pause = if (minutes > 0) ",\"duration\":${minutes * 60_000}" else ""
        val (code, _) = StatusChecker.post("$base/control/protection", "{\"enabled\":$on$pause}", h)
        return when {
            code !in 200..299 -> failed(code)
            on -> "Protection on"
            minutes > 0 -> "Paused for $minutes minutes"
            else -> "Protection off"
        }
    }

    private fun arrCommand(base: String, key: String, api: String, name: String): String {
        val (code, _) = StatusChecker.post("$base/api/$api/command", "{\"name\":\"$name\"}", mapOf("X-Api-Key" to key))
        return if (code in 200..299) "Queued: $name" else failed(code)
    }

    private fun aria(base: String, secret: String, method: String): String {
        val params = if (secret.isNotEmpty()) "[\"token:$secret\"]" else "[]"
        val (code, _) = StatusChecker.post(base, "{\"jsonrpc\":\"2.0\",\"id\":\"a\",\"method\":\"$method\",\"params\":$params}")
        return if (code == 200) "Done" else failed(code)
    }

    private fun failed(code: Int): String = "Failed (HTTP $code)"
}
