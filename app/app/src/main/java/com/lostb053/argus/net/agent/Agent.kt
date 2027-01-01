package com.lostb053.argus.net.agent

import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONArray
import org.json.JSONObject

/** One host as reported by argus-agent's GET /v1/status. */
@androidx.compose.runtime.Immutable
data class HostHealth(
    val name: String,
    /** "local" when the agent runs on this host, "ssh" when it reads it over SSH. */
    val source: String,
    /** False when the agent's last collection failed; the numbers below are then from [lastOkAt]. */
    val ok: Boolean,
    val error: String?,
    val lastOkAt: String?,
    val hostname: String,
    val platform: String,
    val uptimeSec: Long,
    val cpuPercent: Double?,
    val cores: Int,
    val memUsed: Long,
    val memTotal: Long,
    val memPercent: Double?,
    val disks: List<DiskHealth>,
    val drives: List<DriveHealth> = emptyList(),
    val units: List<UnitHealth> = emptyList(),
    /** What the agent finds wrong with this host, e.g. "server / 93% full". */
    val issues: List<String> = emptyList(),
    /** Share of polls in the last 7 days that worked, in percent, by route ("ssh", "agent"). */
    val reliability: List<Pair<String, Double>> = emptyList(),
    /** The last day's CPU and memory, from agents that keep it. */
    val load: LoadHistory? = null,
) {
    /** True when there are numbers to show, fresh or stale. */
    val hasData: Boolean get() = cpuPercent != null || memPercent != null || disks.isNotEmpty()
}

@androidx.compose.runtime.Immutable
data class DiskHealth(
    val mount: String,
    val used: Long,
    val total: Long,
    val percent: Double,
    /** At the rate it has been filling up. Null when it isn't, or nobody can say yet. */
    val fullInDays: Double? = null,
) {
    /** When it will be full, such as "full in about 5 days", unless that is more than a month away. */
    val soon: String? get() = fullInDays?.takeIf { it <= 30 }?.let { days ->
        val (n, unit) = if (days < 1.5) Math.round(days * 24) to "hour" else Math.round(days) to "day"
        if (n < 1) "full within the hour" else "full in about $n $unit${if (n == 1L) "" else "s"}"
    }
}

/** A physical drive's SMART verdict. [ok] is null when it can't be read; [facts] then says why. [worn] is one that works, but not for much longer. */
@androidx.compose.runtime.Immutable
data class DriveHealth(val name: String, val ok: Boolean?, val facts: String, val worn: Boolean = false)

/** A container, systemd unit or Windows service. */
@androidx.compose.runtime.Immutable
data class UnitHealth(
    val name: String,
    val up: Boolean,
    val watched: Boolean,
    val trouble: Boolean,
    val state: String,
    val container: Boolean = false,
    /** Containers only: state and age, CPU, memory and ports in one line. */
    val facts: String = "",
    /** Containers only: the image, after the Compose project if it has one. */
    val origin: String = "",
)

/** What one agent reports: its machines, an eye for each thing it watches, more about the checks among those, and what is wrong. */
@androidx.compose.runtime.Immutable
data class Report(
    val hosts: List<HostHealth>,
    val eyes: List<Eye>,
    val checks: List<Check> = emptyList(),
    val problems: List<Problem> = emptyList(),
    /** Fixes that somebody wrote on the agent's computer. */
    val custom: List<CustomFix> = emptyList(),
    /** What it leaves alone for now, by the keys that problems have. It doesn't list the problems of those. */
    val paused: Set<String> = emptySet(),
)

/** Talks to argus-agent (https://github.com/lostb053/Argus100). */
object Agent {
    private const val HOSTS = "hosts"
    private const val NAME = "name"
    private const val SOURCE = "source"
    private const val PASSED = "passed"
    private const val ERROR = "error"
    private const val PENDING = "pending"
    private const val UNCORRECTABLE = "uncorrectable"
    private const val NEWLY_BAD = "newlyBad"
    private const val WEAR = "wearPercent"

    /** At or above this, a disk or memory bar turns amber. */
    const val WARN_PERCENT = 80.0
    private const val WORN_PERCENT = 90

    /** At or above this, it turns red and (with alerts on) notifies. */
    const val CRIT_PERCENT = 90.0

    /** Fetches what the agent at [base] reports, or null when it can't be read (offline, wrong token). */
    fun fetch(base: String, token: String): Report? {
        if (token.isBlank()) return null
        val body = StatusChecker.get("$base/v1/status", auth(token)) ?: return null
        return try {
            val hosts = parse(body)
            Report(
                hosts,
                Eyes.parse(body),
                Check.parse(body),
                reported(body) ?: problems(hosts).map { Problem(it.key, it.value) },
                CustomFix.parse(body),
                paused(body),
            )
        } catch (e: org.json.JSONException) {
            android.util.Log.w("Argus", "argus-agent at $base sent an unreadable status", e)
            null
        }
    }

    /** [fetch], with each route's reliability added when the agent keeps a log of it. */
    fun fetchWithReliability(base: String, token: String): Report? {
        val report = fetch(base, token) ?: return null
        val routes = attempt("reliability log") { StatusChecker.get("$base/v1/reliability", auth(token))?.let(::parseReliability) }.orEmpty()
        return report.copy(hosts = report.hosts.map { it.copy(reliability = routes[it.name].orEmpty()) })
    }

    /** The headers for a request with this [login], which may name the agent's certificate. See [Pin]. */
    fun auth(login: String): Map<String, String> {
        val (token, print) = Pin.split(login)
        return mapOf("Authorization" to "Bearer $token") + if (print == null) emptyMap() else mapOf(Pin.HEADER to print)
    }

    /** Runs [read], or logs why it failed and returns null: no connection, an unreadable answer, or keys that don't open.
     *  Those types share no parent but Exception, so anything else is thrown on. */
    fun <T> attempt(what: String, read: () -> T?): T? = try {
        read()
    } catch (e: Exception) { // skipcq: KT-W1009, KT-W1005
        when (e) {
            is java.io.IOException, is org.json.JSONException, is java.security.GeneralSecurityException, is IllegalArgumentException -> {
                android.util.Log.w("Argus", "argus-agent: $what", e)
                null
            }
            else -> throw e
        }
    }

    /** Parses GET /v1/reliability into each host's routes and their success over 7 days. The local machine has no route. */
    fun parseReliability(body: String): Map<String, List<Pair<String, Double>>> =
        JSONObject(body).optJSONArray(HOSTS).objects().filter { it.optString(SOURCE) != "local" }.mapNotNull { h ->
            val week = h.optJSONArray("windows").objects().firstOrNull { it.optString(NAME) == "7d" && it.optInt("polls") > 0 }
            week?.let { h.optString(NAME) to (h.optString(SOURCE) to it.optDouble("successPercent", 0.0)) }
        }.groupBy({ it.first }, { it.second })

    /** The agent's own list of problems in the body of GET /v1/status, or null from an agent too old to send one. */
    fun reported(body: String): List<Problem>? = JSONObject(body).optJSONArray("problems")?.objects()?.map {
        Problem(it.optString("key"), it.optString("text"), FixKind.from(it.optString("fix")), it.optJSONArray("covers").strings())
    }

    private fun paused(body: String): Set<String> =
        JSONObject(body).optJSONArray("paused").objects().flatMap { it.optJSONArray("covers").strings() + it.optString("key") }.toSet()

    private fun JSONArray?.strings(): List<String> = if (this == null) emptyList() else (0 until length()).map { optString(it) }

    private fun drive(d: JSONObject) = DriveHealth(
        name = d.optString("model").ifBlank { d.optString("device") },
        ok = if (d.has(PASSED)) d.optBoolean(PASSED) && d.optInt(PENDING) == 0 && d.optInt(UNCORRECTABLE) == 0 && d.optInt(NEWLY_BAD) == 0 else null,
        facts = d.optString(ERROR).ifBlank {
            listOfNotNull(
                if (d.has(PASSED) && !d.optBoolean(PASSED)) "FAILING" else null,
                d.optInt("tempC").takeIf { it > 0 }?.let { "$it °C" },
                if (d.has(WEAR)) "${d.optInt(WEAR)}% worn" else null,
                d.optInt(PENDING).takeIf { it > 0 }?.let { "$it unreadable sectors" },
                d.optInt(UNCORRECTABLE).takeIf { it > 0 }?.let { "$it uncorrectable errors" },
                d.optInt(NEWLY_BAD).takeIf { it > 0 }?.let { "$it newly bad sectors" },
            ).joinToString(" · ")
        },
        // Agents before 1.7 don't say how they judge a drive.
        worn = d.optString("level").let { if (it.isEmpty()) d.optInt(WEAR) >= WORN_PERCENT else it == "warn" },
    )

    private fun unit(u: JSONObject): UnitHealth {
        val state = u.optString("state")
        val container = u.optString("kind") == "docker"
        val ports = u.optJSONArray("ports")
        return UnitHealth(
            name = u.optString(NAME),
            up = u.optBoolean("up"),
            watched = u.optBoolean("watched"),
            trouble = u.optBoolean("trouble"),
            state = state,
            container = container,
            facts = if (!container) {
                ""
            } else {
                listOfNotNull(
                    u.optString("detail").ifBlank { state },
                    u.optDouble("cpuPercent").takeUnless { it.isNaN() }?.let { "CPU %.1f%%".format(it) },
                    u.optLong("memory").takeIf { it > 0 }?.let { "RAM ${StatusChecker.humanBytes(it)}" },
                    (0 until (ports?.length() ?: 0)).joinToString { ports?.optString(it).orEmpty() }.ifBlank { null },
                ).joinToString(" · ")
            },
            origin = listOf(u.optString("project"), u.optString("image")).filter { it.isNotBlank() }.joinToString(" · "),
        )
    }

    /** Parses the body of GET /v1/status. */
    fun parse(body: String): List<HostHealth> {
        val hosts = JSONObject(body).optJSONArray(HOSTS) ?: return emptyList()
        val reported = reported(body)
        return hosts.objects().map { h ->
            val host = h.optJSONObject("host")
            val cpu = h.optJSONObject("cpu")
            val mem = h.optJSONObject("memory")
            HostHealth(
                name = h.optString(NAME),
                source = h.optString(SOURCE),
                ok = h.optBoolean("ok"),
                error = h.optString(ERROR).ifBlank { null },
                lastOkAt = h.optString("lastOkAt").ifBlank { null },
                hostname = host?.optString("hostname").orEmpty(),
                platform = host?.optString("platform").orEmpty(),
                uptimeSec = host?.optLong("uptimeSec") ?: 0,
                cpuPercent = cpu?.optDouble("percent")?.takeUnless { it.isNaN() },
                cores = cpu?.optInt("cores") ?: 0,
                memUsed = mem?.optLong("used") ?: 0,
                memTotal = mem?.optLong("total") ?: 0,
                memPercent = mem?.optDouble("usedPercent")?.takeUnless { it.isNaN() },
                disks = h.optJSONArray("disks").objects().map { d ->
                    DiskHealth(
                        d.optString("mount"),
                        d.optLong("used"),
                        d.optLong("total"),
                        d.optDouble("usedPercent", 0.0),
                        d.optDouble("fullInDays").takeUnless { it.isNaN() },
                    )
                },
                drives = h.optJSONArray("drives").objects().map(::drive),
                units = h.optJSONArray("units").objects().map(::unit),
            ).let { parsed ->
                parsed.copy(issues = reported?.filter { it.key.startsWith("${parsed.name}:") }?.map { it.text } ?: problems(listOf(parsed)).values.toList())
            }
        }
    }

    /**
     * Problems worth a notification, keyed so a change can be detected between runs:
     * "<host>:down", "<host>:mem", "<host>:disk:<mount>". Each maps to a short human label.
     */
    fun problems(hosts: List<HostHealth>): Map<String, String> {
        val out = linkedMapOf<String, String>()
        hosts.forEach { h ->
            if (!h.ok) out["${h.name}:down"] = "${h.name} not reporting"
            if (!h.ok) return@forEach // stale numbers shouldn't raise or clear alerts
            h.memPercent?.takeIf { it >= CRIT_PERCENT }?.let { out["${h.name}:mem"] = "${h.name} memory ${it.toInt()}%" }
            h.disks.filter { it.percent >= CRIT_PERCENT }.forEach { d ->
                out["${h.name}:disk:${d.mount}"] = "${h.name} ${d.mount} ${d.percent.toInt()}% full"
            }
        }
        return out
    }

    /** Short summary for the service card line. */
    fun summary(hosts: List<HostHealth>): List<Pair<String, String>> {
        val bad = hosts.sumOf { it.issues.size }
        return listOf("machines" to "${hosts.size}", "health" to if (bad == 0) "ok" else "$bad issue(s)")
    }

    fun uptimeText(sec: Long): String {
        val d = sec / 86_400
        val h = sec % 86_400 / 3600
        val m = sec % 3600 / 60
        return when {
            d > 0 -> "${d}d ${h}h"
            h > 0 -> "${h}h ${m}m"
            else -> "${m}m"
        }
    }

    private fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }
}
