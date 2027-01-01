package com.lostb053.argus.net.agent

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Service
import com.lostb053.argus.net.services.ServiceStatus
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/** How a thing is. The agent sends these names in lower case. */
enum class Level {
    OK, WARN, CRIT, DOWN, UNKNOWN,

    /** It wasn't watched at the time that is looked back at. */
    NONE;

    val bad: Boolean get() = this == WARN || this == CRIT || this == DOWN

    companion object {
        fun from(s: String): Level = entries.firstOrNull { it.name.equals(s, true) } ?: UNKNOWN
    }
}

/** One thing that is watched, such as a service, a disk or a backup. */
@androidx.compose.runtime.Immutable
data class Eye(
    /** Stays the same as long as it is watched. */
    val key: String,
    val kind: String,
    val name: String,
    /** The machine it is on, if any. */
    val host: String,
    val level: Level,
    /** How it is, in a few words. */
    val note: String,
) {
    val title: String get() = if (host.isEmpty() || host == name) name else "$name on $host"

    /** Whether it is in trouble, as the agent sees it, and not only worth a look: a disk above 80% isn't yet, one that will soon be full is. */
    val trouble: Boolean get() = level == Level.CRIT || level == Level.DOWN || level == Level.WARN && (side == 2 || kind == "drive" || checked || note == Eyes.STRANGER || note.startsWith("will "))

    /** Whether it is a [Check]. */
    val checked: Boolean get() = kind == LOGIN || kind == BACKUP

    /** The part of the tail it is in: what runs on the left, machines and disks in the middle, containers on the right. */
    val side: Int get() = when (kind) {
        MACHINE, "disk", "drive" -> 1
        "container", "unit" -> 2
        else -> 0
    }

    companion object {
        const val SERVICE = "service"
        const val MACHINE = "machine"
        const val LOGIN = "login"
        const val BACKUP = "backup"
    }
}

object Eyes {
    /** Stands for how something is until it has been looked at. */
    const val CHECKING = "checking…"
    const val HIDDEN = "can't be seen from here"

    /** Said of an agent that answers, but no longer lets this phone in. */
    const val STRANGER = "doesn't know this phone; pair it again"

    /** What the agent watches, from the body of GET /v1/status. Empty from an agent too old to say. */
    fun parse(body: String): List<Eye> {
        val list = JSONObject(body).optJSONArray("eyes") ?: return emptyList()
        return eyes(list)
    }

    private fun eyes(list: JSONArray): List<Eye> = (0 until list.length()).mapNotNull { list.optJSONObject(it) }.map {
        Eye(it.optString("key"), it.optString("kind"), it.optString("name"), it.optString("host"), Level.from(it.optString("level")), it.optString("note"))
    }

    /** What each agent watches, without how it is: by the time it is read that is old. */
    fun toCache(reports: Map<String, Report>): String = JSONObject().apply {
        reports.forEach { (id, r) ->
            put(id, JSONArray(r.eyes.map { JSONObject().put("key", it.key).put("kind", it.kind).put("name", it.name).put("host", it.host) }))
        }
    }.toString()

    fun fromCache(text: String?): Map<String, Report> = try {
        val o = JSONObject(text ?: "{}")
        o.keys().asSequence().associateWith { Report(emptyList(), eyes(o.getJSONArray(it)).map { e -> e.copy(note = CHECKING) }) }
    } catch (_: JSONException) {
        emptyMap() // only a cache: the agent will be asked again
    }

    fun keyOf(s: Service): String = Eye.SERVICE + ":" + s.id

    /** What this phone calls something that an agent calls [key]. Only services have IDs of their own here, from [idHere]. */
    fun keyHere(key: String, idHere: (String) -> String): String =
        if (key.startsWith("${Eye.SERVICE}:")) "${Eye.SERVICE}:" + idHere(key.substringAfter(':')) else key

    /**
     * Everything the dashboard watches: its services as this phone sees them, then what the [agents] watch besides.
     * A machine that two agents watch counts once.
     */
    fun all(cfg: Config, status: Map<String, ServiceStatus>, agents: Collection<List<Eye>>): List<Eye> =
        cfg.services.map { s ->
            val st = status[s.id]
            val (level, note) = when {
                st == null -> Level.UNKNOWN to CHECKING
                st.hidden -> Level.UNKNOWN to HIDDEN
                st.stranger -> Level.WARN to STRANGER
                st.online -> Level.OK to "up" + st.latencyMs?.let { ", $it ms" }.orEmpty()
                else -> Level.CRIT to "down" + st.error?.let { ": $it" }.orEmpty()
            }
            Eye(keyOf(s), Eye.SERVICE, s.name, cfg.host(s.hostId)?.name.orEmpty(), level, note)
        } + agents.flatten().filter { it.kind != Eye.SERVICE }.distinctBy { it.key }
}
