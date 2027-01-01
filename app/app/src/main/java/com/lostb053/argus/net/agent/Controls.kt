package com.lostb053.argus.net.agent

import androidx.compose.runtime.Immutable
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONArray
import org.json.JSONObject

/** What can be done with something that runs, or should. An agent knows them by their names in lower case. */
enum class ServiceAction(val label: String) {
    START("Start"),
    RESTART("Restart"),
    STOP("Stop"),

    /** Runs one of the fixes that somebody wrote for the service. */
    FIX("Run"),
    ;

    val word: String get() = name.lowercase()

    companion object {
        fun from(s: String): ServiceAction? = entries.firstOrNull { it.word == s }
    }
}

/** What an agent does by itself about a service that went down. It is one thing at most, and an agent knows it by [word]. */
@Immutable
data class ByItself(val word: String, val label: String) {
    companion object {
        val NOTHING = ByItself("auto-off", "Nothing")
        val RESTART = ByItself("auto-on", "Restart it")
        fun run(fix: OwnFix) = ByItself("auto-fix:${fix.id}", fix.name)
    }
}

/** One of the fixes that somebody wrote for a service on the agent's computer, by its name. [can] is false while it can't be run. */
@Immutable
data class OwnFix(val id: String, val name: String, val can: Boolean) {
    val word: String get() = "fix:$id"
}

/** One log of a service, by the name that the agent gives it. */
@Immutable
data class LogName(val id: String, val name: String)

/** How a service runs, and what its agent can do with it. [running] is null when that isn't known. */
@Immutable
data class Control(
    val key: String,
    val on: Boolean,
    val kind: String,
    val name: String,
    val host: String,
    val running: Boolean?,
    val offers: List<ServiceAction>,
    val byItself: ByItself,
    val canAuto: Boolean,
    val gaveUp: Boolean,
    val note: String,
    val logs: List<LogName>,
    val fixes: List<OwnFix> = emptyList(),
) {
    /** What it can do by itself. */
    val choices: List<ByItself> get() =
        listOf(ByItself.NOTHING) + listOfNotNull(ByItself.RESTART.takeIf { canAuto || byItself == it }) + fixes.map(ByItself::run)

    val kindText: String get() = when (kind) {
        "docker" -> "Container"
        "program" -> "Program"
        "windows" -> "Windows service"
        "systemd" -> "System service"
        else -> ""
    }

    /** Programs are ended for it, and nothing starts by itself what was stopped. Both are worth a question. */
    fun wantsAsking(action: ServiceAction): Boolean = action == ServiceAction.STOP || action == ServiceAction.RESTART && kind == "program"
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
        val fixes = o.optJSONArray("fixes").objects().map { OwnFix(it.optString("id"), it.optString("name"), it.optBoolean("can")) }
        val auto = fixes.firstOrNull { it.id == o.optString("autoFix") }?.let(ByItself::run)
        return Control(
            key = o.getString("key"), on = o.optBoolean("on"), kind = o.optString("kind"), name = o.optString("name"), host = o.optString("host"),
            running = when (o.optString("state")) {
                "running" -> true
                "stopped" -> false
                else -> null
            },
            offers = o.optJSONArray("do").strings().mapNotNull(ServiceAction::from),
            byItself = auto ?: if (o.optBoolean("auto")) ByItself.RESTART else ByItself.NOTHING, canAuto = o.optBoolean("canAuto"),
            gaveUp = o.optBoolean("gaveUp"), note = o.optString("note"),
            logs = o.optJSONArray("logs").objects().map { LogName(it.optString("id"), it.optString("name")) }, fixes = fixes,
        )
    }

    private fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }

    private fun JSONArray?.strings(): List<String> = if (this == null) emptyList() else (0 until length()).map { optString(it) }

    /** Null from an agent that is older than this, or out of reach. */
    fun fetch(k: Keeper): Control? =
        Agent.attempt("asking how a service runs") { StatusChecker.get("${k.base}/v1/controls/${k.id}", Agent.auth(k.agent.apiKey))?.let(::parse) }

    /** Has a fix of the service run. */
    fun run(k: Keeper, fix: OwnFix): Outcome = Fixes.ask(k.base, k.agent, PREFIX + k.id, fix.word)

    fun ask(k: Keeper, action: ServiceAction): Outcome = Fixes.ask(k.base, k.agent, PREFIX + k.id, action.word)

    /** Says what is done by itself once it is down. */
    fun auto(k: Keeper, what: ByItself): Outcome = Fixes.ask(k.base, k.agent, PREFIX + k.id, what.word)

    /** The end of a log. It comes encrypted, as anything may be in it. */
    fun log(k: Keeper, log: String): Outcome = Fixes.signed(k.base, k.agent, "$PREFIX${k.id}\u0000log:$log") { proof ->
        proof.put("service", k.id).put("log", log)
        Agent.attempt("reading a log") {
            opened(StatusChecker.post("${k.base}/v1/log", proof.toString(), Agent.auth(k.agent.apiKey), PATIENCE_SECONDS), k.agent.pairing)
        }
            ?: Outcome(false, "The log couldn't be read.")
    }

    private fun opened(answer: Pair<Int, String?>, secret: String): Outcome =
        if (answer.first in 200..299) Outcome(true, AgentServices.unseal(answer.second.orEmpty(), secret, LOG_PURPOSE)) else Fixes.answer(answer, "text")

    private const val PATIENCE_SECONDS = 60L
}
