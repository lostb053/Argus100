package com.lostb053.argus.net.agent

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.History
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget
import com.lostb053.argus.data.arranged
import com.lostb053.argus.data.newId
import com.lostb053.argus.net.derive
import com.lostb053.argus.net.network.Resolver
import com.lostb053.argus.net.services.KeyFetcher
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/** The services an argus-agent watches, as it last reported them. IDs are the agent's own. */
data class AgentCatalog(
    val hosts: List<Host>,
    val services: List<Service>,
    val status: Map<String, ServiceStatus>,
    val uptime: Map<String, History.Summary>,
    /** The agent offers its API keys, encrypted, to paired phones. */
    val keysShared: Boolean,
    /** API keys by service ID and SSH keys by terminal ID (see [sshKey]), once opened with the pairing secret. */
    val keys: Map<String, String> = emptyMap(),
    /** The SSH logins the agent uses. Their hosts are in [hosts] or [terminalHosts]. */
    val terminals: List<SshTarget> = emptyList(),
    val terminalHosts: List<Host> = emptyList(),
    /** The response this came from, for the cache. */
    val raw: String = "",
) {
    fun sshKey(terminal: SshTarget): String = keys[SSH_KEY + terminal.id].orEmpty()

    val apiKeyCount: Int get() = keys.keys.count { !it.startsWith(SSH_KEY) }

    private companion object {
        const val SSH_KEY = "ssh:"
    }
}

/** The phone's own config plus everything the agents bring. */
data class Merged(
    val config: Config,
    /** Agent services by their ID in [config]. */
    val status: Map<String, ServiceStatus> = emptyMap(),
    val uptime: Map<String, History.Summary> = emptyMap(),
)

/** Takes over services from argus-agent, so the phone only needs to know the agent. */
object AgentServices {
    /** Stands for the address in the status of a service the agent checked. */
    const val VIA = "agent"
    private const val HOSTS = "hosts"
    private const val SERVICES = "services"
    private const val STATUS = "status"
    private const val UPTIME = "uptime"
    private const val KEYS = "keys"
    private const val SSH = "ssh"
    private const val BODY = "body"
    private const val ID = "id"
    private const val DAY = "day"
    private const val WEEK = "week"
    private const val ONLINE = "online"
    private const val KEYS_INFO = "argus-agent keys v1"
    private const val GCM_TAG_BITS = 128

    /** Parses the body of GET /v1/services. */
    fun parse(body: String): AgentCatalog {
        val o = JSONObject(body)
        val services = o.optJSONArray(SERVICES).objects()
        return AgentCatalog(
            hosts = hosts(o.optJSONArray(HOSTS)),
            services = Config.fromJson(JSONObject().put(SERVICES, JSONArray(services))).services,
            status = services.mapNotNull { s -> s.optJSONObject(STATUS)?.let { s.getString(ID) to status(it) } }.toMap(),
            uptime = services.mapNotNull { s -> s.optJSONObject(UPTIME)?.let { s.getString(ID) to uptime(it) } }.toMap(),
            keysShared = o.optBoolean("keysShared"),
            raw = body,
            terminals = Config.fromJson(JSONObject().put(SSH, o.optJSONArray(SSH) ?: JSONArray())).ssh,
            terminalHosts = hosts(o.optJSONArray("terminalHosts")),
        )
    }

    private fun hosts(list: JSONArray?): List<Host> = Config.fromJson(JSONObject().put(HOSTS, list ?: JSONArray())).hosts

    private fun status(o: JSONObject) = ServiceStatus(
        online = o.optBoolean(ONLINE),
        httpCode = o.optInt("httpCode").takeIf { it > 0 },
        latencyMs = if (o.optBoolean(ONLINE)) o.optLong("latencyMs") else null,
        via = VIA,
        error = o.optString("error").ifBlank { null },
        certificate = o.optString("certificate").ifBlank { null },
    )

    private fun uptime(o: JSONObject): History.Summary {
        val b = o.optJSONArray("buckets")
        return History.Summary(
            day = if (o.isNull(DAY)) null else o.getDouble(DAY).toFloat(),
            week = if (o.isNull(WEEK)) null else o.getDouble(WEEK).toFloat(),
            buckets = if (b == null) emptyList() else (0 until b.length()).map { if (b.isNull(it)) null else b.getDouble(it).toFloat() },
        )
    }

    /**
     * What to show for a service when only the agent checked it this time: its result, with the details the phone
     * read [before]. [url] is where this phone would open it.
     */
    fun withoutAsking(agents: ServiceStatus, before: ServiceStatus?, url: String?): ServiceStatus =
        agents.copy(url = url, details = if (agents.online) before?.details.orEmpty() else emptyList())

    /** The services of the agents in [ids], from [merged], that those agents have a result for. */
    fun checkedBy(ids: Set<String>, merged: Merged): Map<String, ServiceStatus> = merged.status.filterKeys { it.substringBefore(':') in ids }

    /**
     * What to show for service [id] when this phone only got [direct] from it: the result of its agent, which may reach
     * it when the phone can't. Only the agents in [ids] answered this time. What others said before may no longer be so.
     * Those in [mute] are up, but tell this phone nothing: unless something here says otherwise, it isn't known how
     * their services are.
     */
    fun seenBy(ids: Set<String>, merged: Merged, id: String, direct: ServiceStatus, mute: Set<String> = emptySet()): ServiceStatus = when {
        direct.online -> direct
        id.contains(':') && id.substringBefore(':') in mute && !direct.answered && direct.error != StatusChecker.REFUSED -> direct.copy(
            hidden = true,
            error = null,
        )
        else -> checkedBy(ids, merged)[id]?.takeIf { it.online }?.copy(url = direct.url) ?: direct
    }

    private fun normal(a: Address) = Resolver.stripHost(a.address).lowercase()

    /** Whether [now] has an address that [before] didn't have. */
    fun newAddress(before: Host, now: Host): Boolean {
        val known = before.addresses.map(::normal).filter { it.isNotBlank() }.toSet()
        return known.isNotEmpty() && now.addresses.map(::normal).any { it.isNotBlank() && it !in known }
    }

    fun shareAddress(a: List<Address>, b: List<Address>): Boolean {
        val known = a.map(::normal).filter { it.isNotBlank() }.toSet()
        return b.any { normal(it) in known }
    }

    /** Services set up on the phone that [agentId] watches too: the phone's ID to the agent's. */
    fun twins(cfg: Config, catalog: AgentCatalog): Map<String, String> {
        val out = mutableMapOf<String, String>()
        cfg.services.filter { it.type != ServiceType.AGENT }.forEach { mine ->
            val myHost = cfg.host(mine.hostId) ?: return@forEach
            catalog.services.firstOrNull { theirs ->
                val host = catalog.hosts.firstOrNull { it.id == theirs.hostId }
                host != null && theirs.port == mine.port && KeyFetcher.matchKey(theirs) == KeyFetcher.matchKey(mine) &&
                    shareAddress(myHost.addresses, host.addresses)
            }?.let { out[mine.id] = it.id }
        }
        return out
    }

    /** The ID this phone has for a service of [agent], from the agent's own: that of its [twins], or one made from both. */
    fun idHere(cfg: Config, agent: String, catalog: AgentCatalog?): (String) -> String {
        val mine = catalog?.let { twins(cfg, it) }.orEmpty().entries.associate { (mine, theirs) -> theirs to mine }
        return { mine[it] ?: "$agent:$it" }
    }

    /** The phone's own copies that can go because the agent covers them. One with a key the agent doesn't share stays. */
    fun replaceable(cfg: Config, catalog: AgentCatalog): List<Service> {
        val twins = twins(cfg, catalog)
        return cfg.services.filter { s -> twins[s.id]?.let { !KeyFetcher.usable(s.apiKey) || it in catalog.keys } ?: false }
    }

    /**
     * Adds what the agents watch to [cfg]. A service the phone has set up itself wins over an agent's, and a host
     * with an address in common is the same host.
     */
    fun merge(cfg: Config, catalogs: Map<String, AgentCatalog>): Merged {
        var out = cfg
        val status = mutableMapOf<String, ServiceStatus>()
        val uptime = mutableMapOf<String, History.Summary>()
        cfg.services.filter { it.type == ServiceType.AGENT }.forEach { agent ->
            val catalog = catalogs[agent.id] ?: return@forEach
            val taken = twins(out, catalog).values.toSet()
            val hostIds = mutableMapOf<String, String>()
            catalog.services.filter { it.id !in taken }.forEach { s ->
                val host = catalog.hosts.firstOrNull { it.id == s.hostId } ?: return@forEach
                val hostId = hostIds.getOrPut(host.id) {
                    out.hosts.firstOrNull { shareAddress(it.addresses, host.addresses) }?.id
                        ?: "${agent.id}:${host.id}".also { id -> out = out.copy(hosts = out.hosts + host.copy(id = id)) }
                }
                val id = "${agent.id}:${s.id}"
                out = out.copy(services = out.services + s.copy(id = id, hostId = hostId, apiKey = catalog.keys[s.id].orEmpty()))
                catalog.status[s.id]?.let { status[id] = it }
                catalog.uptime[s.id]?.let { uptime[id] = it }
            }
        }
        return Merged(out.arranged(), status, uptime)
    }

    /**
     * Adds the agent's terminals to the phone's own, with their SSH keys if the agent shares them. One that is
     * there already is left alone, except that it gets the key when it has no login saved.
     */
    fun addTerminals(cfg: Config, catalog: AgentCatalog): Config = catalog.terminals.fold(cfg) { c, t ->
        val theirs = (catalog.hosts + catalog.terminalHosts).firstOrNull { it.id == t.hostId } ?: return@fold c
        val known = c.hosts.firstOrNull { shareAddress(it.addresses, theirs.addresses) }
        val host = known ?: theirs.copy(id = newId())
        val key = catalog.sshKey(t)
        val mine = c.ssh.firstOrNull { it.hostId == host.id && it.port == t.port && it.username == t.username }
        when {
            mine == null -> c.copy(
                hosts = if (known == null) c.hosts + host else c.hosts,
                // With a key that needs no passphrase, "saved" makes the terminal open without asking.
                ssh = c.ssh + SshTarget(newId(), t.name, host.id, t.port, t.username, savePassword = key.isNotBlank(), privateKey = key),
            )
            key.isNotBlank() && mine.privateKey.isBlank() && mine.password.isBlank() ->
                c.copy(ssh = c.ssh.map { if (it.id == mine.id) it.copy(privateKey = key, savePassword = true) else it })
            else -> c
        }
    }

    /**
     * Opens the body of GET /v1/keys with the secret from the pairing code. Throws GeneralSecurityException when the
     * secret is not the agent's current one, or the data was changed on the way.
     */
    fun openKeys(body: String, secret: String): Map<String, String> {
        val keys = JSONObject(unseal(body, secret, KEYS_INFO))
        return keys.keys().asSequence().associateWith { keys.getString(it) }
    }

    /** Opens what the agent encrypted for this one [purpose]. Throws GeneralSecurityException like [openKeys]. */
    fun unseal(body: String, secret: String, purpose: String): String {
        val o = JSONObject(body)
        fun bytes(name: String) = Base64.getDecoder().decode(o.getString(name))
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, SecretKeySpec(derive(secret, bytes("salt"), purpose), "AES"), GCMParameterSpec(GCM_TAG_BITS, bytes("nonce")))
        c.updateAAD(purpose.toByteArray())
        return String(c.doFinal(bytes("data")), Charsets.UTF_8)
    }

    /**
     * Asks the agent at [base] for its services, and for their keys if it shares them. [old] is the last answer, whose
     * keys are kept when they can't be read right now. Returns null when the agent has no service list or can't be read.
     */
    fun fetch(base: String, agent: Service, old: AgentCatalog?): AgentCatalog? {
        val auth = Agent.auth(agent.apiKey)
        return Agent.attempt("reading services") {
            StatusChecker.get("$base/v1/services", auth)?.let(::parse)?.let { c ->
                c.copy(keys = if (c.keysShared && agent.pairing.isNotBlank()) keys(base, auth, agent.pairing) ?: old?.keys.orEmpty() else emptyMap())
            }
        }
    }

    /** Null when the keys can't be read right now, empty when this phone's pairing secret no longer opens them. */
    private fun keys(base: String, auth: Map<String, String>, secret: String): Map<String, String>? {
        val body = Agent.attempt("reading keys") { StatusChecker.get("$base/v1/keys", auth) } ?: return null
        return Agent.attempt("opening keys; scan the pairing code again") { openKeys(body, secret) }.orEmpty()
    }

    /** For the cache: what each agent last said, with the opened keys. Goes into encrypted storage only. */
    fun toCache(catalogs: Map<String, AgentCatalog>): String =
        JSONObject().apply { catalogs.forEach { (id, c) -> put(id, JSONObject().put(BODY, c.raw).put(KEYS, JSONObject(c.keys as Map<*, *>))) } }.toString()

    fun fromCache(text: String?): Map<String, AgentCatalog> = try {
        val o = JSONObject(text ?: "{}")
        o.keys().asSequence().associateWith { id ->
            val c = o.getJSONObject(id)
            val keys = c.getJSONObject(KEYS)
            // The state and uptime are as old as the cache, so only the list itself is used.
            parse(c.getString(BODY)).copy(keys = keys.keys().asSequence().associateWith { keys.getString(it) }, status = emptyMap())
        }
    } catch (_: JSONException) {
        emptyMap() // only a cache: the agent will be asked again
    }

    private fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }
}
