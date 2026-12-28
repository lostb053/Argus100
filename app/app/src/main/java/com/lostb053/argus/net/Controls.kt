package com.lostb053.argus.net

import androidx.compose.runtime.Immutable
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import org.json.JSONArray
import org.json.JSONObject

/** What can be done with something that runs, or should. An agent knows them by their names in lower case. */
enum class Deed(val label: String) {
    START("Start"), RESTART("Restart"), STOP("Stop"),

    /** Runs the fix that somebody wrote for the service. */
    FIX("Run its fix");

    val word: String get() = name.lowercase()

    companion object {
        fun from(s: String): Deed? = entries.firstOrNull { it.word == s }
    }
}

/** What an agent does by itself about a service that went down. It is one of them at most, and an agent knows them by [word]. */
enum class ByItself(val label: String, val word: String) {
    NOTHING("Nothing", "auto-off"), RESTART("Start it again", "auto-on"), FIX("Run its fix", "auto-fix")
}

/** The fix that somebody wrote for a service on the agent's computer, by its name. [can] is false while it can't be run. */
@Immutable
data class OwnFix(val name: String, val can: Boolean)

/** One log of a service, by the name that the agent gives it. */
@Immutable
data class LogName(val id: String, val name: String)

/** How a service runs, and what its agent can do with it. [running] is null when that isn't known. */
@Immutable
data class Control(
    val key: String, val on: Boolean, val kind: String, val name: String, val host: String, val running: Boolean?,
    val deeds: List<Deed>, val byItself: ByItself, val canAuto: Boolean, val gaveUp: Boolean, val note: String, val logs: List<LogName>, val fix: OwnFix? = null,
) {
    /** What it can do by itself. */
    val choices: List<ByItself> get() = ByItself.entries.filter {
        when (it) {
            ByItself.NOTHING -> true
            ByItself.RESTART -> canAuto || byItself == it
            ByItself.FIX -> fix != null
        }
    }

    val kindText: String get() = when (kind) {
        "docker" -> "Container"
        "program" -> "Program"
        "windows" -> "Windows service"
        "systemd" -> "System service"
        else -> ""
    }

    /** Programs are ended for it, nothing starts by itself what was stopped, and a script can do anything. All are worth a question. */
    fun wantsAsking(deed: Deed): Boolean = deed == Deed.STOP || deed == Deed.FIX || deed == Deed.RESTART && kind == "program"
}

/** The [agent] that looks after a service, where it answers, and the [id] that it has for the service. */
data class Keeper(val agent: Service, val base: String, val id: String)

/** What an agent can do with a single service. */
object Controls {
    private const val LOG_PURPOSE = "argus-agent log v1"
    private const val PREFIX = "service:"

    /** Finds the agent behind a service of this phone, through its own ID or that of its twin. [url] is where an agent answers. */
    fun behind(cfg: Config, catalogs: Map<String, AgentCatalog>, id: String, url: (String) -> String?): Keeper? {
        cfg.services.filter { it.type == ServiceType.AGENT }.forEach { agent ->
            val theirs = if (id.startsWith("${agent.id}:")) id.substringAfter(':') else catalogs[agent.id]?.let { AgentServices.twins(cfg, it)[id] }
            val base = url(agent.id)
            if (theirs != null && base != null) return Keeper(agent, base, theirs)
        }
        return null
    }

    fun parse(body: String): Control {
        val o = JSONObject(body)
        val fix = o.optJSONObject("fix")?.let { OwnFix(it.optString("name"), it.optBoolean("can")) }
        return Control(
            key = o.getString("key"), on = o.optBoolean("on"), kind = o.optString("kind"), name = o.optString("name"), host = o.optString("host"),
            running = when (o.optString("state")) { "running" -> true; "stopped" -> false; else -> null },
            deeds = o.optJSONArray("do").strings().mapNotNull(Deed::from) + listOfNotNull(Deed.FIX.takeIf { fix?.can == true }),
            byItself = when { o.optBoolean("autoFix") -> ByItself.FIX; o.optBoolean("auto") -> ByItself.RESTART; else -> ByItself.NOTHING }, canAuto = o.optBoolean("canAuto"),
            gaveUp = o.optBoolean("gaveUp"), note = o.optString("note"),
            logs = o.optJSONArray("logs").let { l -> (0 until (l?.length() ?: 0)).mapNotNull { l?.optJSONObject(it) } }.map { LogName(it.optString("id"), it.optString("name")) }, fix = fix,
        )
    }

    private fun JSONArray?.strings(): List<String> = if (this == null) emptyList() else (0 until length()).map { optString(it) }

    /** Null from an agent that is older than this, or out of reach. */
    fun fetch(k: Keeper): Control? =
        Agent.attempt("asking how a service runs") { StatusChecker.get("${k.base}/v1/controls/${k.id}", Agent.auth(k.agent.apiKey))?.let(::parse) }

    fun ask(k: Keeper, deed: Deed): Outcome = Fixes.ask(k.base, k.agent, PREFIX + k.id, deed.word)

    /** Says what is done by itself once it is down. */
    fun auto(k: Keeper, what: ByItself): Outcome = Fixes.ask(k.base, k.agent, PREFIX + k.id, what.word)

    /** The end of a log. It comes encrypted, as anything may be in it. */
    fun log(k: Keeper, log: String): Outcome = Fixes.signed(k.base, k.agent, "$PREFIX${k.id}\u0000log:$log") { proof ->
        proof.put("service", k.id).put("log", log)
        Agent.attempt("reading a log") { opened(StatusChecker.post("${k.base}/v1/log", proof.toString(), Agent.auth(k.agent.apiKey), PATIENCE_SECONDS), k.agent.pairing) }
            ?: Outcome(false, "The log couldn't be read.")
    }

    private fun opened(answer: Pair<Int, String?>, secret: String): Outcome =
        if (answer.first in 200..299) Outcome(true, AgentServices.unseal(answer.second.orEmpty(), secret, LOG_PURPOSE)) else Fixes.answer(answer, "text")

    private const val PATIENCE_SECONDS = 60L
}
