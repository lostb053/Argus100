package com.lostb053.argus.data

import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

fun newId(): String = UUID.randomUUID().toString().take(8)

/** One way to reach a host, e.g. its LAN IP (home Wi-Fi) or its VPN IP. Lower priority number = tried first. */
data class Address(
    val label: String,
    val address: String,
    val priority: Int,
    /** If set, this address is preferred while connected to this Wi-Fi name and skipped to the end otherwise. */
    val ssid: String = "",
)

data class Host(val id: String, val name: String, val addresses: List<Address>)

private const val API_KEY = "API key"

enum class ServiceType(val label: String, val keyHint: String) {
    GENERIC("Other", ""),
    SONARR("Sonarr", API_KEY),
    RADARR("Radarr", API_KEY),
    PROWLARR("Prowlarr", API_KEY),
    SABNZBD("SABnzbd", API_KEY),
    JELLYFIN("Jellyfin", "API key (for streams)"),
    VAULTWARDEN("Vaultwarden", ""),
    ADGUARD("AdGuard Home", "username:password"),
    NAVIDROME("Navidrome", "username:password"),
    THELOUNGE("The Lounge", ""),
    STATISTARR("Statistarr", ""),
    TRILIUM("Trilium", ""),
    AUTHELIA("Authelia", ""),
    OLIVETIN("OliveTin", ""),
    FILEBROWSER("File Browser", ""),
    NOTIFIARR("Notifiarr", ""),
    ARIA2("Aria2", "RPC secret"),
    AGENT("Argus Agent", "Token"),
    ;

    companion object {
        fun from(s: String?): ServiceType = entries.firstOrNull { it.name.equals(s, true) } ?: GENERIC
    }
}

data class Service(
    val id: String,
    val name: String,
    val type: ServiceType,
    val hostId: String,
    val scheme: String = "http",
    val port: Int,
    val path: String = "",
    val apiKey: String = "",
    /** Argus Agent only: the secret from its pairing code, which opens the API keys it shares. */
    val pairing: String = "",
    /** Counts errors of the server itself, such as 502, as being up. */
    val anyAnswer: Boolean = false,
)

data class SshTarget(
    val id: String,
    val name: String,
    val hostId: String,
    val port: Int = 22,
    val username: String,
    val password: String = "",
    val savePassword: Boolean = false,
    val privateKey: String = "",
    /** Server host key pinned on first connect (base64 of the raw key blob). Empty = not pinned yet. */
    val hostKey: String = "",
)

data class Config(
    val hosts: List<Host>,
    val services: List<Service>,
    val ssh: List<SshTarget>,
    val snippets: List<String> = DEFAULT_SNIPPETS,
    /** How the user arranged things, see Order.kt. */
    val order: List<String> = emptyList(),
    /** The WireGuard tunnel that leads home, to turn on from the dashboard. */
    val vpnTunnel: String = "",
    /** The parts of the dashboard of which only the title is shown, by their keys in Order.kt. */
    val folded: List<String> = emptyList(),
) {
    fun host(id: String) = hosts.firstOrNull { it.id == id }

    fun toJson(includeSecrets: Boolean = true): JSONObject = JSONObject().apply {
        put("hosts", hosts.jsonArray { it.toJson() })
        put("services", services.jsonArray { it.toJson(includeSecrets) })
        put("snippets", JSONArray(snippets))
        if (order.isNotEmpty()) put("order", JSONArray(order))
        if (vpnTunnel.isNotBlank()) put("vpnTunnel", vpnTunnel)
        if (folded.isNotEmpty()) put("folded", JSONArray(folded))
        put("ssh", ssh.jsonArray { it.toJson(includeSecrets) })
    }

    companion object {
        fun fromJson(o: JSONObject): Config {
            val hosts = o.optJSONArray("hosts").objects().map { h ->
                Host(
                    id = h.optString("id").ifBlank { newId() },
                    name = h.optString("name"),
                    addresses = h.optJSONArray("addresses").objects().map { a ->
                        Address(a.optString("label"), a.optString("address"), a.optInt("priority", 1), a.optString("ssid"))
                    },
                )
            }
            fun hostRef(v: String): String = hosts.firstOrNull { it.id == v }?.id ?: hosts.firstOrNull { it.name.equals(v, true) }?.id ?: v
            val services = o.optJSONArray("services").objects().map { s ->
                Service(
                    id = s.optString("id").ifBlank { newId() },
                    name = s.optString("name"),
                    type = ServiceType.from(s.optString("type")),
                    hostId = hostRef(s.optString("host")),
                    scheme = s.optString("scheme", "http").ifBlank { "http" },
                    port = s.optInt("port", 80),
                    path = s.optString("path"),
                    apiKey = s.optString("apiKey"),
                    pairing = s.optString("pairing"),
                    anyAnswer = s.optBoolean("anyAnswer"),
                )
            }
            val ssh = o.optJSONArray("ssh").objects().map { t ->
                SshTarget(
                    id = t.optString("id").ifBlank { newId() },
                    name = t.optString("name"),
                    hostId = hostRef(t.optString("host")),
                    port = t.optInt("port", 22),
                    username = t.optString("username"),
                    password = t.optString("password"),
                    savePassword = t.optBoolean("savePassword", false),
                    privateKey = t.optString("privateKey"),
                    hostKey = t.optString("hostKey"),
                )
            }
            fun strings(name: String) = o.optJSONArray(name)?.let { a -> (0 until a.length()).map { a.optString(it) }.filter { it.isNotBlank() } }
            return Config(
                hosts,
                services,
                ssh,
                strings("snippets") ?: DEFAULT_SNIPPETS,
                strings("order").orEmpty(),
                o.optString("vpnTunnel"),
                strings("folded").orEmpty(),
            )
        }

        val DEFAULT_SNIPPETS = listOf("uptime", "df -h", "free -h", "top", "journalctl -f")

        private fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }

        /** What a new installation starts with. */
        fun empty() = Config(emptyList(), emptyList(), emptyList())
    }
}

private fun <T> List<T>.jsonArray(json: (T) -> JSONObject): JSONArray = JSONArray().also { a -> forEach { a.put(json(it)) } }

private fun Host.toJson(): JSONObject = JSONObject().put("id", id).put("name", name).put(
    "addresses",
    addresses.jsonArray { a ->
        JSONObject().put("label", a.label).put("address", a.address).put("priority", a.priority).put("ssid", a.ssid)
    },
)

private fun Service.toJson(includeSecrets: Boolean): JSONObject = JSONObject().also { o ->
    o.put("id", id).put("name", name).put("type", type.name.lowercase())
    o.put("host", hostId).put("scheme", scheme).put("port", port).put("path", path)
    if (anyAnswer) o.put("anyAnswer", true)
    if (includeSecrets) {
        o.put("apiKey", apiKey)
        if (pairing.isNotBlank()) o.put("pairing", pairing)
    }
}

private fun SshTarget.toJson(includeSecrets: Boolean): JSONObject = JSONObject().also { o ->
    o.put("id", id).put("name", name).put("host", hostId).put("port", port)
    o.put("username", username).put("savePassword", savePassword)
    if (hostKey.isNotBlank()) o.put("hostKey", hostKey)
    if (includeSecrets) o.put("password", if (savePassword) password else "").put("privateKey", privateKey)
}
