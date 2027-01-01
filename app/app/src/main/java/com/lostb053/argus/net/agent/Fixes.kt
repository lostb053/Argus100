package com.lostb053.argus.net.agent

import androidx.compose.runtime.Immutable
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Service
import com.lostb053.argus.net.derive
import com.lostb053.argus.net.hmac
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONException
import org.json.JSONObject
import java.util.Base64

/** What an agent can do about something that is in trouble. It sends these names in lower case. */
enum class FixKind {
    /** It doesn't run, so it can be started. */
    START,

    /** It runs, but not as it should. */
    RESTART,

    /** Somebody has asked for that already. */
    BUSY,
    ;

    companion object {
        /** Null when there is nothing it can do. */
        fun from(s: String): FixKind? = entries.firstOrNull { it.name.equals(s, true) }
    }
}

/** Something an agent finds wrong. Its [key] stays the same for as long as it lasts. */
@Immutable
data class Problem(
    val key: String,
    val text: String,
    val kind: FixKind? = null,
    /** The keys of what is only down because of this, such as the services on a machine that is off. */
    val covers: List<String> = emptyList(),
)

/** What the [agent] with this ID can do about [name], which it calls [key]. */
@Immutable
data class Fix(val agent: String, val key: String, val name: String, val kind: FixKind) {
    /** The same for as long as it lasts, and different from those of all other agents. */
    val id: String get() = "$agent/$key"
}

/** A script that somebody added on the agent's computer, by its name. What it runs stays there. */
@Immutable
data class CustomFix(val key: String, val name: String, val host: String, val busy: Boolean) {
    companion object {
        /** From the body of GET /v1/status. Empty from an agent before 1.6, and while fixes are switched off in it. */
        fun parse(body: String): List<CustomFix> {
            val list = JSONObject(body).optJSONArray("custom") ?: return emptyList()
            return (0 until list.length()).mapNotNull {
                list.optJSONObject(it)
            }.map { CustomFix(it.optString("key"), it.optString("name"), it.optString("host"), it.optBoolean("busy")) }
        }
    }
}

/** How it went, in words. */
@Immutable
data class Outcome(val well: Boolean, val text: String)

/** Gets going again what stopped, with the help of the agent that knows how it runs. */
object Fixes {
    private const val PURPOSE = "argus-agent fix v1"
    private const val HASH_BYTES = 32

    /** An agent answers once it is well again, and gives up before this. */
    private const val PATIENCE_SECONDS = 95L

    /** Everything that the agents behind [reports] can do something about, by the key of its [Eye] on this phone. */
    fun all(cfg: Config, catalogs: Map<String, AgentCatalog>, reports: Map<String, Report>): Map<String, Fix> {
        val out = mutableMapOf<String, Fix>()
        reports.forEach { (agent, report) ->
            val here = AgentServices.idHere(cfg, agent, catalogs[agent])
            val names = report.eyes.associate { it.key to it.name }
            report.problems.forEach { p ->
                if (p.kind != null) out.putIfAbsent(Eyes.keyHere(p.key, here), Fix(agent, p.key, names[p.key] ?: p.key.substringAfterLast(':'), p.kind))
            }
        }
        return out
    }

    /**
     * Has the [agent] at [base] do something about [key], and waits for up to a minute and a half to hear how it went.
     * Without [what] that is whatever gets it going again.
     */
    fun ask(base: String, agent: Service, key: String, what: String = ""): Outcome {
        val about = JSONObject().put("key", key)
        if (what.isNotEmpty()) about.put("do", what)
        return signed(base, agent, if (what.isEmpty()) key else "$key\u0000$what") { proof ->
            proof.keys().forEach { about.put(it, proof.get(it)) }
            Agent.attempt("starting something") {
                answer(StatusChecker.post("$base/v1/fix", about.toString(), Agent.auth(agent.apiKey), PATIENCE_SECONDS), "text")
            }
                ?: Outcome(false, "The connection to the agent broke off. It may be done all the same.")
        }
    }

    /** Asks the [agent] for a challenge, and hands the proof that this phone may ask for [what] to [send]. */
    internal fun signed(base: String, agent: Service, what: String, send: (JSONObject) -> Outcome): Outcome {
        if (agent.pairing.isBlank()) return Outcome(false, "Only a phone that was paired with the agent's code may do that. Scan a new code, under Settings.")
        val given =
            Agent.attempt("asking to do something") { answer(StatusChecker.post("$base/v1/fix/challenge", "{}", Agent.auth(agent.apiKey)), "challenge") }
                ?: return Outcome(false, "The agent doesn't answer right now.")
        if (!given.well) return given
        val proof = Base64.getEncoder().encodeToString(proof(agent.pairing, given.text, what))
        return send(JSONObject().put("challenge", given.text).put("proof", proof))
    }

    /**
     * Shows that this phone has the pairing [secret], without sending it: the connection isn't encrypted. Each
     * [challenge] of the agent counts once, so nobody can use what they have overheard.
     */
    fun proof(secret: String, challenge: String, key: String): ByteArray =
        hmac(derive(secret, ByteArray(HASH_BYTES), PURPOSE), "$challenge\u0000$key".toByteArray())

    /** What the agent says under [name], or why it doesn't want to. */
    internal fun answer(answer: Pair<Int, String?>, name: String): Outcome {
        val (code, body) = answer
        val said = try {
            JSONObject(body.orEmpty())
        } catch (_: JSONException) {
            JSONObject()
        }
        return if (code in 200..299) {
            Outcome(true, said.getString(name))
        } else {
            Outcome(false, said.optString("error").ifBlank { "the agent refused (HTTP $code)" }.replaceFirstChar { it.uppercase() }.trimEnd('.') + ".")
        }
    }
}
