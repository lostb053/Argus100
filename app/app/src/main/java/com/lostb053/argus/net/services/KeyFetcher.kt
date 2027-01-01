package com.lostb053.argus.net.services

import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.network.KeyRoad
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.Credentials
import okhttp3.FormBody
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/**
 * Pulls API keys straight out of each app, so they don't have to be copied by hand.
 * Tries without logging in first (many setups skip auth on the LAN), then with the given login.
 * The login itself is never stored, except for apps whose "key" is the login (AdGuard, Navidrome).
 */
object KeyFetcher {
    /** A real key, not blank and not a masked placeholder like "********". */
    fun usable(key: String): Boolean = key.isNotBlank() && !key.all { it == '*' }

    data class Result(val service: Service, val key: String?, val message: String)

    val supported = setOf(
        ServiceType.SONARR,
        ServiceType.RADARR,
        ServiceType.PROWLARR,
        ServiceType.SABNZBD,
        ServiceType.JELLYFIN,
        ServiceType.ADGUARD,
        ServiceType.NAVIDROME,
    )

    private class Jar : CookieJar {
        val all = mutableListOf<Cookie>()
        override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
            cookies.forEach { c ->
                all.removeAll { it.name == c.name && it.domain == c.domain }
                all += c
            }
        }
        override fun loadForRequest(url: HttpUrl) = all.filter { it.matches(url) }
    }

    private fun client(jar: Jar) = OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS).readTimeout(10, TimeUnit.SECONDS)
        .followRedirects(true).addNetworkInterceptor(KeyGuard).addNetworkInterceptor(KeyRoad).cookieJar(jar).build()

    private fun OkHttpClient.text(req: Request): Pair<Int, String> = newCall(req).execute().use { r -> r.code to (r.body.string()) }

    private val lastNote = ThreadLocal<String?>()

    suspend fun fetch(s: Service, base: String, user: String, pass: String): Result = withContext(Dispatchers.IO) {
        lastNote.set(null)
        try {
            val key0 = when (s.type) {
                ServiceType.SONARR, ServiceType.RADARR, ServiceType.PROWLARR -> arr(base, user, pass)
                ServiceType.SABNZBD -> sab(base, user, pass)
                ServiceType.JELLYFIN -> jellyfin(base, user, pass)
                ServiceType.ADGUARD -> adguard(base, user, pass)
                ServiceType.NAVIDROME -> navidrome(base, user, pass)
                else -> null
            }
            val key = key0?.takeIf { usable(it) }
            if (key == null) {
                Result(s, null, if (user.isBlank()) "needs a login" else (lastNote.get() ?: "login didn't work"))
            } else {
                Result(s, key, "key saved")
            }
        } catch (e: Exception) { // No connection, or an answer that isn't what it should be: both are shown. skipcq: KT-W1009
            Result(s, null, StatusChecker.words(e) ?: e.message?.take(80) ?: e.javaClass.simpleName)
        }
    }

    private const val API_KEY = "apiKey"
    private const val AUTHORIZATION = "Authorization"
    private val ARR_KEY = Regex("""apiKey["']?\s*[:=]\s*["']([A-Za-z0-9]{20,})["']""")

    /** Sonarr/Radarr/Prowlarr serve their key to the web UI in /initialize.json (v4+) or /initialize.js (older). */
    private fun arr(base: String, user: String, pass: String): String? {
        val jar = Jar()
        val c = client(jar)
        initialized(c, base, null)?.let { return it }
        if (user.isBlank()) return null
        initialized(c, base, Credentials.basic(user, pass))?.let { return it }
        // Forms login sets a cookie, after which the UI endpoints work.
        c.text(
            Request.Builder().url("$base/login?returnUrl=%2F")
                .post(FormBody.Builder().add("username", user).add("password", pass).add("rememberMe", "true").build()).build(),
        )
        if (jar.all.isEmpty()) lastNote.set("login rejected (no session cookie)")
        initialized(c, base, null)?.let { return it }
        return fromHostSettings(c, base, loggedIn = jar.all.isNotEmpty())
    }

    /** The key in what the web UI loads first. */
    private fun initialized(c: OkHttpClient, base: String, auth: String?): String? {
        for (path in listOf("/initialize.json", "/initialize.js")) {
            val b = Request.Builder().url(base + path)
            if (auth != null) b.header(AUTHORIZATION, auth)
            val (code, body) = c.text(b.build())
            if (code == 200) (keyIn(body) ?: ARR_KEY.find(body)?.groupValues?.get(1))?.let { return it }
        }
        return null
    }

    /** Newer builds (Sonarr v5, Radarr 7) may leave the key out of initialize.json; the host settings API still returns it to a logged-in browser. */
    private fun fromHostSettings(c: OkHttpClient, base: String, loggedIn: Boolean): String? {
        for (v in listOf("v3", "v1")) {
            val (code, body) = c.text(Request.Builder().url("$base/api/$v/config/host").header("X-Requested-With", "XMLHttpRequest").build())
            if (code == 200) keyIn(body)?.let { return it }
            if (loggedIn) lastNote.set("logged in, but key not exposed (HTTP $code)")
        }
        return null
    }

    private fun keyIn(body: String): String? = if (body.trimStart().startsWith("{")) JSONObject(body).optString(API_KEY).takeIf { it.isNotBlank() } else null

    /**
     * Prowlarr keeps the API key of every Sonarr/Radarr it syncs to. Returns keys by "port/path" of each app's base URL.
     */
    fun fromProwlarr(prowlarrBase: String, prowlarrKey: String): Map<String, String> {
        val (code, body) = client(Jar()).text(Request.Builder().url("$prowlarrBase/api/v1/applications").header("X-Api-Key", prowlarrKey).build())
        if (code != 200) return emptyMap()
        val apps = org.json.JSONArray(body)
        val out = mutableMapOf<String, String>()
        for (i in 0 until apps.length()) {
            val fields = apps.getJSONObject(i).optJSONArray("fields") ?: continue
            val map = (0 until fields.length()).associate { fields.getJSONObject(it).let { f -> f.optString("name") to f.optString("value") } }
            val url = map["baseUrl"]?.toHttpUrlOrNull() ?: continue
            // Newer Prowlarr masks stored keys as "********"; those are useless.
            val key = map[API_KEY]?.takeIf { usable(it) } ?: continue
            out["${url.port}${url.encodedPath.trimEnd('/')}"] = key
        }
        return out
    }

    fun matchKey(s: Service): String = "${s.port}" + s.path.trim().trimEnd('/').let { if (it.isNotEmpty() && !it.startsWith("/")) "/$it" else it }

    // SAB 4.x/5.x render the key as <input id="apikey_display" value="..."> (older skins used id/name "apikey").
    private val SAB_KEY = listOf(
        Regex("""id=["']apikey(?:_display)?["'][^>]*value=["']([a-f0-9]{32})["']"""),
        Regex("""value=["']([a-f0-9]{32})["'][^>]*id=["']apikey(?:_display)?["']"""),
        Regex("""name=["']apikey["'][^>]*value=["']([a-f0-9]{32})["']"""),
    )

    /** SABnzbd shows the key on Config > General. */
    private fun sab(base: String, user: String, pass: String): String? {
        val jar = Jar()
        val c = client(jar)
        fun read(): String? {
            for (path in listOf("/config/general/", "/config/general")) {
                val (code, body) = c.text(Request.Builder().url(base + path).build())
                if (code != 200) continue
                SAB_KEY.firstNotNullOfOrNull { it.find(body)?.groupValues?.get(1) }?.let { return it }
            }
            return null
        }
        read()?.let { return it }
        if (user.isBlank()) return null
        // SAB's login route is /login (no trailing slash): a redirect would turn the POST into a GET and drop the form.
        val (code, _) = c.text(
            Request.Builder().url("$base/login")
                .post(FormBody.Builder().add("username", user).add("password", pass).add("remember_me", "1").build()).build(),
        )
        if (code == 429) {
            lastNote.set("too many failed logins, try again later")
            return null
        }
        if (jar.all.isEmpty()) lastNote.set("login rejected (no session cookie)")
        return read()
    }

    /** The Authorization header for a Jellyfin token. Version 12 no longer takes X-Emby-Token by default. */
    fun jellyfinAuth(token: String) = """MediaBrowser Token="$token""""

    /** Jellyfin: log in, then create (or reuse) an API key named "Argus". Falls back to the session token for non-admins. */
    private fun jellyfin(base: String, user: String, pass: String): String? {
        if (user.isBlank()) return null
        val c = client(Jar())
        val hdr = """MediaBrowser Client="Argus", Device="Android", DeviceId="argus-app", Version="1""""
        val (code, body) = c.text(
            Request.Builder().url("$base/Users/AuthenticateByName")
                .header(AUTHORIZATION, hdr)
                .post(JSONObject().put("Username", user).put("Pw", pass).toString().toByteArray().toRequestBody("application/json".toMediaType())).build(),
        )
        if (code != 200) return null
        val token = JSONObject(body).optString("AccessToken").ifBlank { return null }
        fun existing(): String? {
            val (kc, kb) = c.text(Request.Builder().url("$base/Auth/Keys").header(AUTHORIZATION, jellyfinAuth(token)).build())
            if (kc != 200) return null
            val items = JSONObject(kb).optJSONArray("Items") ?: return null
            return (0 until items.length()).map { items.getJSONObject(it) }
                .firstOrNull { it.optString("AppName") == "Argus" }?.optString("AccessToken")?.ifBlank { null }
        }
        existing()?.let { return it }
        c.text(
            Request.Builder().url("$base/Auth/Keys?app=Argus").header(AUTHORIZATION, jellyfinAuth(token))
                .post(ByteArray(0).toRequestBody(null)).build(),
        )
        return existing() ?: token
    }

    /** AdGuard Home uses the login itself; only keep it if it works. */
    private fun adguard(base: String, user: String, pass: String): String? {
        if (user.isBlank()) return null
        val (code, _) = client(Jar()).text(
            Request.Builder().url("$base/control/status")
                .header(AUTHORIZATION, Credentials.basic(user, pass)).build(),
        )
        return if (code == 200) "$user:$pass" else null
    }

    /** Navidrome (Subsonic API) also uses the login; verify with a ping. */
    private fun navidrome(base: String, user: String, pass: String): String? {
        if (user.isBlank()) return null
        val (code, body) = client(Jar()).text(Request.Builder().url("$base/rest/ping.view?" + Subsonic.authQuery(user, pass)).build())
        if (code != 200) return null
        val ok = JSONObject(body).optJSONObject("subsonic-response")?.optString("status") == "ok"
        return if (ok) "$user:$pass" else null
    }
}
