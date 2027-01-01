package com.lostb053.argus.net.services

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.OtherAgentException
import com.lostb053.argus.net.agent.Pin
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.net.network.Resolver
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.Credentials
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.security.cert.CertPathValidatorException
import java.security.cert.CertificateException
import java.security.cert.CertificateExpiredException
import java.security.cert.CertificateNotYetValidException
import java.security.cert.X509Certificate
import java.time.LocalTime
import java.time.format.DateTimeFormatter
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.SSLPeerUnverifiedException
import javax.net.ssl.X509TrustManager

/** Reads a service's extra details into [out]. */
private typealias Fetcher = (base: String, key: String, out: MutableList<Pair<String, String>>) -> Unit

@androidx.compose.runtime.Immutable
data class ServiceStatus(
    val online: Boolean,
    val httpCode: Int? = null,
    val latencyMs: Long? = null,
    val url: String? = null,
    val via: String? = null,
    val details: List<Pair<String, String>> = emptyList(),
    val error: String? = null,
    /** It could not be seen from the network the phone is on, which says nothing about how it is. See [Away]. */
    val hidden: Boolean = false,
    /** What is wrong with its certificate, such as "has expired". It is up all the same. */
    val certificate: String? = null,
) {
    /** Something answered, even if only to say that it is broken. */
    val answered: Boolean get() = online || httpCode != null

    /** It is an agent that is up, but doesn't tell this phone anything. */
    val stranger: Boolean get() = online && details.any { it.second == Eyes.STRANGER }
}

object StatusChecker {
    private const val VERSION = "version"
    private const val HEALTH = "health"
    private const val QUEUE = "queue"
    private const val STATUS = "status"
    private const val API_KEY_HEADER = "X-Api-Key"
    private const val SERIES = "series"
    private const val ERROR = "error"
    private const val SPEED = "speed"
    private const val SERVER_ERROR = 500

    private val client = OkHttpClient.Builder()
        .connectTimeout(4, TimeUnit.SECONDS)
        .readTimeout(6, TimeUnit.SECONDS)
        .followRedirects(true)
        .addNetworkInterceptor(KeyGuard)
        .addNetworkInterceptor(KeyRoad)
        .build()

    /**
     * For a service whose certificate isn't trusted, only to see whether it answers. It never sends a key, and nothing
     * that comes back is used but the status code.
     */
    private val lax: OkHttpClient by lazy {
        @android.annotation.SuppressLint("CustomX509TrustManager")
        val anyone = object : X509TrustManager {
            @android.annotation.SuppressLint("TrustAllX509TrustManager")
            override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = Unit

            @android.annotation.SuppressLint("TrustAllX509TrustManager")
            override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) = Unit
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }
        val tls = SSLContext.getInstance("TLS").apply { init(null, arrayOf(anyone), null) }
        client.newBuilder().sslSocketFactory(tls.socketFactory, anyone).hostnameVerifier { _, _ -> true }.build()
    }

    /** Why [e] says that a certificate isn't trusted, or null when it is about something else. */
    internal fun distrust(e: Throwable): String? {
        val causes = generateSequence(e) { it.cause }.take(8).toList()
        return when {
            causes.any { it is SSLPeerUnverifiedException } -> "is for another name"
            causes.any { it is CertificateExpiredException } -> "has expired"
            causes.any { it is CertificateNotYetValidException } -> "isn't valid yet"
            causes.any { it is CertificateException || it is CertPathValidatorException } -> "isn't from anyone this phone trusts"
            else -> null
        }
    }

    /** Said of a service whose machine is there, but where nothing listens on its port. */
    internal const val REFUSED = "connection refused"

    /** Why there was no answer, in the words that the agent uses where it can be. */
    internal fun silence(e: Throwable): String = words(e) ?: if (e is IllegalArgumentException) "its address can't be used" else "the connection broke off"

    /** What went wrong with the connection, or null when [e] is about something else. */
    internal fun words(e: Throwable): String? {
        val causes = generateSequence(e) { it.cause }.take(8).toList()
        return when {
            causes.any { it is OtherAgentException } -> "this is another agent than the one you paired"
            causes.any { it is UnknownHostException } -> "its name can't be looked up"
            causes.any { it is SocketTimeoutException } -> "no answer in time"
            causes.any { it is SSLException } -> distrust(e)?.let { "its certificate $it" } ?: "no secure connection"
            causes.any { it is ConnectException && it.message.orEmpty().contains("refused", true) } -> REFUSED
            causes.any { it is ConnectException || it is NoRouteToHostException } -> "no connection"
            else -> null
        }
    }

    fun baseUrl(service: Service, address: String): String {
        val host = Resolver.stripHost(address).let { if (it.contains(":")) "[$it]" else it }
        val path = service.path.trim().trimEnd('/').let { if (it.isNotEmpty() && !it.startsWith("/")) "/$it" else it }
        return "${service.scheme}://$host:${service.port}$path"
    }

    /** [address] skips the per-service probe when the caller already picked the host's address. */
    suspend fun check(service: Service, host: Host?, ssid: String?, withDetails: Boolean = true, address: Address? = null): ServiceStatus =
        withContext(Dispatchers.IO) {
            if (host == null) return@withContext ServiceStatus(false, error = "No machine set")
            val addr = address ?: Resolver.pick(host, service.port, ssid).first
            if (addr == null) return@withContext ServiceStatus(false, error = "Its machine has no addresses")
            val base = baseUrl(service, addr.address)
            fun look(with: OkHttpClient, certificate: String?): ServiceStatus {
                val start = System.nanoTime()
                return with.newCall(Request.Builder().url("$base/").get().build()).execute().use { r ->
                    val ms = (System.nanoTime() - start) / 1_000_000
                    val trouble = trouble(service, r.code)
                    val details = if (withDetails && trouble == null && certificate == null) detailsOrWhy(service, base) else emptyList()
                    ServiceStatus(trouble == null, r.code, ms, base, addr.label.ifBlank { addr.address }, details, trouble, certificate = certificate)
                }
            }
            try {
                val pin = if (service.type == ServiceType.AGENT) Pin.split(service.apiKey).second else null
                if (pin != null) {
                    look(Pin.client(pin, client), null)
                } else {
                    try {
                        look(client, null)
                    } catch (e: SSLException) {
                        look(lax, distrust(e) ?: throw e)
                    }
                }
            } catch (e: Exception) { // An address that can't be used is as bad as no answer. skipcq: KT-W1009
                ServiceStatus(false, url = base, via = addr.label.ifBlank { addr.address }, error = silence(e))
            }
        }

    /**
     * Why an answer doesn't count as being up, or null when it does. A proxy still answers for a service that has crashed.
     * Anything below 500, such as asking for a login, shows that it runs.
     */
    internal fun trouble(service: Service, code: Int): String? = if (code >= SERVER_ERROR && !service.anyAnswer) "error $code" else null

    /** With [patience], in seconds, it waits longer than usual for the answer. */
    internal fun post(url: String, body: String, headers: Map<String, String> = emptyMap(), patience: Long? = null): Pair<Int, String?> {
        val (b, with) = request(url, headers)
        val c = if (patience == null) with else with.newBuilder().readTimeout(patience, TimeUnit.SECONDS).build()
        c.newCall(b.post(body.toRequestBody("application/json".toMediaType())).build()).execute().use { r -> return r.code to r.body.string() }
    }

    internal fun get(url: String, headers: Map<String, String> = emptyMap()): String? {
        val (b, with) = request(url, headers)
        with.newCall(b.build()).execute().use { r -> return if (r.isSuccessful) r.body.string() else null }
    }

    /** For DELETE requests, whose answer says nothing of interest. */
    internal fun delete(url: String, headers: Map<String, String>) {
        val (b, with) = request(url, headers)
        with.newCall(b.delete().build()).execute().close()
    }

    /** For PUT requests, whose answer says nothing of interest. */
    internal fun put(url: String, body: String, headers: Map<String, String>) {
        val (b, with) = request(url, headers)
        with.newCall(b.put(body.toRequestBody("application/json".toMediaType())).build()).execute().close()
    }

    /** With a [Pin.HEADER], what is sent goes encrypted to the one agent that it is for, whatever the [url] says. */
    private fun request(url: String, headers: Map<String, String>): Pair<Request.Builder, OkHttpClient> {
        val pin = headers[Pin.HEADER]
        val b = Request.Builder().url(if (pin == null) url else url.replaceFirst("http://", "https://"))
        (headers - Pin.HEADER).forEach { (k, v) -> b.header(k, v) }
        return b to if (pin == null) client else Pin.client(pin, client)
    }

    private fun detailsOrWhy(s: Service, base: String): List<Pair<String, String>> = try {
        details(s, base)
    } catch (e: Exception) { // It is up, even if what it says about itself makes no sense. skipcq: KT-W1009
        listOf("info" to (e.message ?: "unavailable"))
    }

    private fun details(s: Service, base: String): List<Pair<String, String>> {
        val out = mutableListOf<Pair<String, String>>()
        detailFetchers[s.type]?.invoke(base, s.apiKey.trim(), out)
        return out.filter { it.second.isNotBlank() }
    }

    /** How to read extra details for each service type. Types missing here get the online check only. */
    private val detailFetchers: Map<ServiceType, Fetcher> = mapOf<ServiceType, Fetcher>(
        ServiceType.SONARR to { b, k, o -> arr(b, k, o, SERIES) },
        ServiceType.RADARR to { b, k, o -> arr(b, k, o, "movie") },
        ServiceType.PROWLARR to this::prowlarr,
        ServiceType.SABNZBD to this::sabnzbd,
        ServiceType.JELLYFIN to { b, _, o -> jellyfin(b, o) },
        ServiceType.VAULTWARDEN to { b, _, o -> vaultwarden(b, o) },
        ServiceType.ADGUARD to this::adguard,
        ServiceType.NAVIDROME to this::navidrome,
        ServiceType.STATISTARR to { b, _, o -> statistarr(b, o) },
        ServiceType.ARIA2 to this::aria2,
        ServiceType.AUTHELIA to { b, _, o -> healthStatus("$b/api/health", o) },
        ServiceType.FILEBROWSER to { b, _, o -> healthStatus("$b/health", o) },
        ServiceType.TRILIUM to { b, _, o -> healthStatus("$b/api/health-check", o) },
        ServiceType.AGENT to this::agent,
    )

    /** Sonarr ([list] = "series") and Radarr ([list] = "movie"). */
    private fun arr(base: String, key: String, out: MutableList<Pair<String, String>>, list: String) {
        if (key.isEmpty()) return
        val h = mapOf(API_KEY_HEADER to key)
        get("$base/api/v3/system/status", h)?.let { out += VERSION to JSONObject(it).optString(VERSION) }
        get("$base/api/v3/queue?pageSize=1", h)?.let { out += QUEUE to JSONObject(it).optInt("totalRecords").toString() }
        get("$base/api/v3/health", h)?.let { out += HEALTH to healthText(JSONArray(it)) }
        get("$base/api/v3/$list", h)?.let { out += (if (list == SERIES) SERIES else "movies") to JSONArray(it).length().toString() }
    }

    private fun prowlarr(base: String, key: String, out: MutableList<Pair<String, String>>) {
        if (key.isEmpty()) return
        val h = mapOf(API_KEY_HEADER to key)
        get("$base/api/v1/system/status", h)?.let { out += VERSION to JSONObject(it).optString(VERSION) }
        get("$base/api/v1/indexer", h)?.let { arr ->
            val a = JSONArray(arr)
            val enabled = (0 until a.length()).count { a.getJSONObject(it).optBoolean("enable") }
            out += "indexers" to "$enabled/${a.length()} on"
        }
        get("$base/api/v1/health", h)?.let { out += HEALTH to healthText(JSONArray(it)) }
    }

    private fun sabnzbd(base: String, key: String, out: MutableList<Pair<String, String>>) {
        get("$base/api?mode=version&output=json")?.let { out += VERSION to JSONObject(it).optString(VERSION) }
        if (key.isEmpty()) return
        val q = get("$base/api?mode=queue&output=json&apikey=$key")?.let { JSONObject(it).optJSONObject(QUEUE) } ?: return
        out += STATUS to q.optString(STATUS)
        out += QUEUE to q.optString("noofslots")
        out += SPEED to (q.optString(SPEED).trim().ifBlank { "0" } + "B/s")
        out += "left" to q.optString("sizeleft")
    }

    private fun jellyfin(base: String, out: MutableList<Pair<String, String>>) {
        get("$base/System/Info/Public")?.let {
            val o = JSONObject(it)
            out += VERSION to o.optString("Version")
            out += "server" to o.optString("ServerName")
        }
    }

    private fun vaultwarden(base: String, out: MutableList<Pair<String, String>>) {
        get("$base/api/version")?.let { out += VERSION to it.trim().trim('"') }
        if (get("$base/alive") != null) out += "alive" to "yes"
    }

    private fun adguard(base: String, key: String, out: MutableList<Pair<String, String>>) {
        val h = authHeader(key)
        get("$base/control/status", h)?.let {
            val o = JSONObject(it)
            out += VERSION to o.optString(VERSION)
            out += "protection" to protection(o.optBoolean("protection_enabled"), o.optLong("protection_disabled_duration"), LocalTime.now())
        }
        get("$base/control/stats", h)?.let {
            val o = JSONObject(it)
            val q = o.optLong("num_dns_queries")
            val b = o.optLong("num_blocked_filtering")
            out += "queries" to q.toString()
            if (q > 0) out += "blocked" to "${b * 100 / q}%"
        }
    }

    /** AdGuard's protection, which may be paused for another [pausedMillis]. */
    internal fun protection(on: Boolean, pausedMillis: Long, now: LocalTime): String = when {
        on -> "on"
        pausedMillis > 0 -> "paused until " + DateTimeFormatter.ofPattern("HH:mm").format(now.plusNanos(pausedMillis * 1_000_000))
        else -> "OFF"
    }

    private fun navidrome(base: String, key: String, out: MutableList<Pair<String, String>>) {
        if (!key.contains(":")) return
        val user = key.substringBefore(":")
        val pass = key.substringAfter(":")
        get("$base/rest/ping.view?" + Subsonic.authQuery(user, pass))?.let {
            val r = JSONObject(it).optJSONObject("subsonic-response")
            out += VERSION to (r?.optString("serverVersion")?.ifBlank { null } ?: r?.optString(VERSION) ?: "?")
            out += "auth" to (r?.optString(STATUS) ?: "?")
        }
    }

    private fun statistarr(base: String, out: MutableList<Pair<String, String>>) {
        get("$base/api/status")?.let {
            val o = JSONObject(it)
            out += VERSION to o.optString(VERSION)
            val apps = o.optJSONArray("apps")
            if (apps != null) {
                val errs = (0 until apps.length()).count { i -> !apps.getJSONObject(i).isNull(ERROR) && apps.getJSONObject(i).optString(ERROR).isNotBlank() }
                out += "apps" to (if (errs == 0) "${apps.length()} ok" else "$errs error(s)")
            }
            if (o.optBoolean("running")) {
                out += "sync" to "running"
            } else {
                o.optString("last_run").takeIf { s -> s.isNotBlank() && s != "null" }?.let { lr -> out += "last sync" to lr.take(16).replace('T', ' ') }
            }
        }
        get("$base/api/stats?range=7d&redact=true")?.let {
            val t = JSONObject(it).optJSONObject("totals")
            if (t != null) {
                out += "grabs 7d" to t.optInt("total").toString()
                out += "failed" to "%.1f%%".format(t.optDouble("failure_rate", 0.0).let { r -> if (r <= 1.0) r * 100 else r })
            }
        }
    }

    private fun aria2(base: String, key: String, out: MutableList<Pair<String, String>>) {
        val params = if (key.isNotEmpty()) "[\"token:$key\"]" else "[]"
        val (code, body) = post(base, "{\"jsonrpc\":\"2.0\",\"id\":\"p\",\"method\":\"aria2.getGlobalStat\",\"params\":$params}")
        if (code == 200 && body != null) {
            val r = JSONObject(body).optJSONObject("result")
            if (r != null) {
                out += "active" to r.optString("numActive")
                out += "waiting" to r.optString("numWaiting")
                out += SPEED to humanBytes(r.optString("downloadSpeed").toLongOrNull() ?: 0) + "/s"
            }
        } else if (code == 400 || code == 401) {
            out += "auth" to "set RPC secret"
        }
    }

    /** Authelia, File Browser and Trilium: a JSON health endpoint with a STATUS field. */
    private fun healthStatus(url: String, out: MutableList<Pair<String, String>>) {
        get(url)?.let { out += HEALTH to JSONObject(it).optString(STATUS) }
    }

    private fun agent(base: String, key: String, out: MutableList<Pair<String, String>>) {
        if (key.isEmpty()) {
            out += "token" to "not set"
            return
        }
        val hosts = Agent.fetch(base, key)?.hosts
        if (hosts == null) out += STATUS to Eyes.STRANGER else out += Agent.summary(hosts)
    }

    private fun authHeader(userPass: String): Map<String, String> = if (userPass.contains(":")) {
        mapOf("Authorization" to Credentials.basic(userPass.substringBefore(":"), userPass.substringAfter(":")))
    } else {
        emptyMap()
    }

    fun humanBytes(b: Long): String {
        if (b < 1024) return "$b B"
        val u = listOf("KB", "MB", "GB", "TB")
        var v = b / 1024.0
        var i = 0
        while (v >= 1024 && i < u.size - 1) {
            v /= 1024
            i++
        }
        return "%.1f %s".format(v, u[i])
    }

    private fun healthText(a: JSONArray): String {
        if (a.length() == 0) return "ok"
        val errors = (0 until a.length()).count { a.getJSONObject(it).optString("type") == ERROR }
        return if (errors > 0) "$errors error(s)" else "${a.length()} warning(s)"
    }
}
