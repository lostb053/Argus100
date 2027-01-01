package com.lostb053.argus.net.agent

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.newId
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONObject
import java.net.URI
import java.net.URISyntaxException
import java.net.URLDecoder
import java.util.Base64

/** A phone's own login at an agent: its [token] with the agent's fingerprint, and the [secret] it signs with. */
data class Login(val token: String, val secret: String)

/**
 * What the QR code shown by argus-agent holds: how to reach it, and a code that is good for one phone and a few minutes.
 * With it the phone gets a login of its own, over a connection that only the agent with that [fingerprint] can answer.
 */
data class PairingCode(
    val name: String,
    val port: Int,
    val addresses: List<Address>,
    val code: String,
    val fingerprint: String,
    /** The login that an agent up to version 1.6 has in its code, the same for all phones. */
    val shared: Login? = null,
) {
    /** Adds this agent to [cfg], or updates it when it is there already. Returns the new config and the agent's service. */
    fun addTo(cfg: Config, login: Login): Pair<Config, Service> {
        val known = cfg.hosts.firstOrNull { h -> AgentServices.shareAddress(h.addresses, addresses) }
        val host = known ?: Host(newId(), name, addresses)
        val old = known?.let { before(cfg) }
        val agent = (old ?: Service(newId(), "Argus Agent", ServiceType.AGENT, host.id, "http", port))
            .copy(scheme = if (shared == null) "https" else "http", apiKey = login.token, pairing = login.secret)
        return cfg.copy(
            hosts = if (known == null) cfg.hosts + host else cfg.hosts,
            services = if (old == null) cfg.services + agent else cfg.services.map { if (it.id == agent.id) agent else it },
        ) to agent
    }

    /** This agent, if [cfg] has it already. */
    fun before(cfg: Config): Service? {
        val host = cfg.hosts.firstOrNull { h -> AgentServices.shareAddress(h.addresses, addresses) } ?: return null
        return cfg.services.firstOrNull { it.type == ServiceType.AGENT && it.hostId == host.id && it.port == port }
    }

    /** Asks the agent at [address] for this phone's own login, under the [name] that its list will show. */
    fun enter(address: String, name: String, key: String = ""): Pair<Login?, String> {
        shared?.let { return it to "" }
        val base = StatusChecker.baseUrl(Service("", "", ServiceType.AGENT, "", "https", port), address)
        val body = JSONObject().put("kind", "phone").put("name", name).put("code", code).put("key", key).toString()
        val (status, answer) = StatusChecker.post("$base/v1/enter", body, mapOf(Pin.HEADER to fingerprint))
        val o = JSONObject(answer.orEmpty())
        if (status !in 200..299) return null to o.optString("error").ifBlank { "the agent answered HTTP $status" }
        val secret = Base64.getUrlEncoder().withoutPadding().encodeToString(Base64.getDecoder().decode(o.getString("secret")))
        return Login(Pin.join(o.getString(TOKEN), fingerprint), secret) to ""
    }

    companion object {
        private const val TOKEN = "token"

        private val ADDRESS = Regex("[A-Za-z0-9.:_-]+")
        private const val MAX_PORT = 65_535

        /**
         * Reads argus-agent://pair?v=2&name=…&port=…&addr=<address>|<label>&code=…&fp=…, or null if it is something
         * else. Up to version 1.6 of the agent, it was v=1 with token=… and secret=….
         */
        fun parse(text: String): PairingCode? {
            val uri = try {
                URI(text.trim())
            } catch (_: URISyntaxException) {
                return null
            }
            if (uri.scheme != "argus-agent" || uri.host != "pair") return null
            val query = uri.rawQuery.orEmpty().split("&").map { it.substringBefore("=") to URLDecoder.decode(it.substringAfter("=", ""), "UTF-8") }
            fun one(key: String) = query.firstOrNull { it.first == key }?.second.orEmpty()
            val addresses = query.filter { it.first == "addr" }
                .map { (_, v) -> v.substringBefore("|") to v.substringAfter("|", "") }
                .filter { (a, _) -> ADDRESS.matches(a) }
                .mapIndexed { i, (a, label) -> Address(label, a, i + 1) }
            val port = one("port").toIntOrNull() ?: 0
            if (port !in 1..MAX_PORT || addresses.isEmpty()) return null
            val name = one("name").ifBlank { "Argus Agent" }
            return when {
                one("v") == "1" && one(TOKEN).isNotBlank() -> PairingCode(name, port, addresses, "", "", Login(one(TOKEN), one("secret")))
                one("v") == "2" && one("code").isNotBlank() && Pin.split(Pin.join("", one("fp"))).second != null -> PairingCode(
                    name,
                    port,
                    addresses,
                    one("code"),
                    one("fp"),
                )
                else -> null
            }
        }
    }
}
