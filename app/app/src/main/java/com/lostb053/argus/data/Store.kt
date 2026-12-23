package com.lostb053.argus.data

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import org.json.JSONException
import org.json.JSONObject

/** Keeps the whole config (including API keys and saved passwords) in encrypted storage. */
class Store(context: Context) {
    /** Null when the Keystore can't be opened, not even at the second try. */
    private val encrypted = openEncrypted(context) ?: openEncrypted(context)
    private val plain: SharedPreferences = context.getSharedPreferences("argus_fallback", Context.MODE_PRIVATE)

    /** False when the Keystore can't be used: then secrets are kept in memory only and never written in plain text. */
    val isEncrypted: Boolean get() = encrypted != null
    private val prefs: SharedPreferences get() = encrypted ?: plain

    /** Set when something went wrong loading the saved config, so the UI can tell the user. */
    var problem: String? = null
        private set

    init {
        if (encrypted == null) {
            problem = "Secure storage is unavailable on this device. API keys and passwords won't be saved after you close the app."
        } else {
            // Earlier versions fell back to plain storage with secrets included: move that over and erase it.
            plain.getString(KEY_CONFIG, null)?.let { old ->
                if (encrypted.getString(KEY_CONFIG, null) == null) encrypted.edit().putString(KEY_CONFIG, old).commit()
                plain.edit().clear().commit()
            }
        }
    }

    fun load(): Config {
        val raw = prefs.getString(KEY_CONFIG, null) ?: return Config.empty()
        return try {
            Config.fromJson(JSONObject(raw))
        } catch (e: Exception) { // Whatever is wrong with it: the setup must not be lost. skipcq: KT-W1009
            // Keep the unreadable copy instead of letting the next save overwrite it.
            prefs.edit().putString("config_unreadable", raw).remove(KEY_CONFIG).commit()
            problem = "Your saved settings couldn't be read (${e.message ?: e.javaClass.simpleName}), so Argus started empty. " +
                "The old copy was kept; restore a backup to get your setup back."
            Config.empty()
        }
    }

    var alertsEnabled: Boolean
        get() = prefs.getBoolean("alerts", false)
        set(v) { prefs.edit().putBoolean("alerts", v).apply() }

    /** Whether to look for a new version once a day. */
    var updateCheck: Boolean
        get() = prefs.getBoolean("update_check", false)
        set(v) { prefs.edit().putBoolean("update_check", v).apply() }

    /** When that was last done, in epoch milliseconds. */
    var updateCheckedAt: Long
        get() = prefs.getLong("update_checked_at", 0)
        set(v) { prefs.edit().putLong("update_checked_at", v).apply() }

    /** The version last notified about, so each is announced once. */
    var updateAnnounced: String
        get() = prefs.getString("update_announced", null).orEmpty()
        set(v) { prefs.edit().putString("update_announced", v).apply() }

    /** Last known online state per service id, used by the background checker to detect changes. */
    fun lastStates(): Map<String, Boolean> {
        val raw = prefs.getString("last_states", null) ?: return emptyMap()
        return try {
            val o = JSONObject(raw); o.keys().asSequence().associateWith { o.getBoolean(it) }
        } catch (e: JSONException) {
            android.util.Log.w("Argus", "last states are unreadable", e)
            // Only used to detect changes: a bad copy just means one round without change alerts.
            emptyMap()
        }
    }

    fun saveStates(states: Map<String, Boolean>) {
        prefs.edit().putString("last_states", JSONObject(states as Map<*, *>).toString()).apply()
    }

    /** Host health problems already notified (see Agent.problems), so each is announced once. */
    fun lastHealth(): Set<String> =
        prefs.getStringSet("last_health", null)?.toSet().orEmpty()

    fun saveHealth(keys: Set<String>) {
        prefs.edit().putStringSet("last_health", keys).apply()
    }

    /** What the agents last reported (see AgentServices.toCache). It holds API keys, so it is only kept in encrypted storage. */
    var agentCache: String?
        get() = encrypted?.getString("agent_cache", null)
        set(v) { encrypted?.edit()?.putString("agent_cache", v)?.apply() }

    /** What the agents were last seen to watch (see Eyes.toCache), so the dashboard starts with it. */
    var eyesCache: String?
        get() = encrypted?.getString("eyes_cache", null)
        set(v) { encrypted?.edit()?.putString("eyes_cache", v)?.apply() }

    /** Networks the services were reached from without a VPN. */
    val homes: Set<String> get() = prefs.getStringSet(KEY_HOMES, null)?.toSet().orEmpty()

    fun addHome(network: String) {
        val known = homes
        if (network !in known) prefs.edit().putStringSet(KEY_HOMES, known + network).apply()
    }

    /** The services were reached through a VPN before. */
    var vpnWorked: Boolean
        get() = prefs.getBoolean(KEY_VPN_WORKED, false)
        set(v) { prefs.edit().putBoolean(KEY_VPN_WORKED, v).apply() }

    fun forgetNetworks() = prefs.edit().remove(KEY_HOMES).remove(KEY_VPN_WORKED).apply()

    fun save(config: Config) {
        prefs.edit().putString(KEY_CONFIG, config.toJson(includeSecrets = isEncrypted).toString()).apply()
    }

    private companion object {
        const val KEY_CONFIG = "config"
        const val KEY_HOMES = "homes"
        const val KEY_VPN_WORKED = "vpn_worked"

        // Keystore failures come as many unrelated types (GeneralSecurityException, IOException, ProviderException,
        // vendor RuntimeExceptions), so any of them means "no secure storage" rather than a crash.
        fun openEncrypted(context: Context): SharedPreferences? = try {
            val key = MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build()
            EncryptedSharedPreferences.create(
                context, "argus_secure", key,
                EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
                EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
            )
        } catch (e: Exception) { // skipcq: KT-W1009, KT-W1005
            android.util.Log.w("Argus", "Secure storage unavailable", e)
            null
        }
    }
}
