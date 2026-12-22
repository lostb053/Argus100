package com.lostb053.argus.net

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.newId
import java.net.URI
import java.net.URISyntaxException
import java.net.URLDecoder

/** What the QR code shown by argus-agent holds: how to reach it, its token, and the secret that opens shared API keys. */
data class PairingCode(val name: String, val port: Int, val addresses: List<Address>, val token: String, val secret: String) {

    /** Adds this agent to [cfg], or updates it when it is there already. Returns the new config and the agent's service. */
    fun addTo(cfg: Config): Pair<Config, Service> {
        val known = cfg.hosts.firstOrNull { h -> AgentServices.shareAddress(h.addresses, addresses) }
        val host = known ?: Host(newId(), name, addresses)
        val old = cfg.services.firstOrNull { it.type == ServiceType.AGENT && it.hostId == host.id && it.port == port }
        val agent = (old ?: Service(newId(), "Argus Agent", ServiceType.AGENT, host.id, "http", port)).copy(apiKey = token, pairing = secret)
        return cfg.copy(
            hosts = if (known == null) cfg.hosts + host else cfg.hosts,
            services = if (old == null) cfg.services + agent else cfg.services.map { if (it.id == agent.id) agent else it },
        ) to agent
    }

    companion object {
        private val ADDRESS = Regex("[A-Za-z0-9.:_-]+")
        private const val MAX_PORT = 65_535

        /** Reads argus-agent://pair?v=1&name=…&port=…&addr=<address>|<label>&token=…&secret=…, or returns null if it is something else. */
        fun parse(text: String): PairingCode? {
            val uri = try { URI(text.trim()) } catch (_: URISyntaxException) { return null }
            if (uri.scheme != "argus-agent" || uri.host != "pair") return null
            val query = uri.rawQuery.orEmpty().split("&").map { it.substringBefore("=") to URLDecoder.decode(it.substringAfter("=", ""), "UTF-8") }
            fun one(key: String) = query.firstOrNull { it.first == key }?.second.orEmpty()
            val addresses = query.filter { it.first == "addr" }
                .map { (_, v) -> v.substringBefore("|") to v.substringAfter("|", "") }
                .filter { (a, _) -> ADDRESS.matches(a) }
                .mapIndexed { i, (a, label) -> Address(label, a, i + 1) }
            val port = one("port").toIntOrNull() ?: 0
            if (one("v") != "1" || port !in 1..MAX_PORT || addresses.isEmpty() || one("token").isBlank()) return null
            return PairingCode(one("name").ifBlank { "Argus Agent" }, port, addresses, one("token"), one("secret"))
        }
    }
}
