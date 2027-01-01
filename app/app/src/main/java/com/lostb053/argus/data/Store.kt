package com.lostb053.argus.data

import android.content.Context
import androidx.core.content.edit
import com.lostb053.argus.ssh.PhoneKey
import org.json.JSONException
import org.json.JSONObject

/** Keeps the whole config (including API keys and saved passwords) in encrypted storage. */
class Store(private val context: Context) {
    /** Null when the Keystore can't be opened, not even at the second try. */
    private val encrypted = openEncrypted(context) ?: openEncrypted(context)
    private val plain = context.getSharedPreferences("argus_fallback", Context.MODE_PRIVATE)
    private val vault = encrypted ?: Vault(plain, null)

    /** False when the Keystore can't be used: then secrets are kept in memory only and never written in plain text. */
    val isEncrypted: Boolean get() = encrypted != null

    /** Set when something went wrong loading the saved config, so the UI can tell the user. */
    var problem: String? = null
        private set

    init {
        if (encrypted == null) {
            problem = "Secure storage is unavailable on this device. API keys and passwords won't be saved after you close the app."
        } else {
            // Earlier versions fell back to plain storage with secrets included: move that over and erase it.
            plain.getString(KEY_CONFIG, null)?.let { old ->
                if (!encrypted.has(KEY_CONFIG)) encrypted[KEY_CONFIG] = old
                plain.edit(commit = true) { clear() }
            }
            if (!encrypted.has(KEY_CONFIG) && hasOldStore()) {
                problem = "This version stores your settings in a new way and can't read the old ones. Restore a backup, or set Argus up again."
            }
        }
    }

    fun load(): Config = try {
        vault.read(KEY_CONFIG)?.let { Config.fromJson(JSONObject(it)) } ?: Config.empty()
    } catch (e: Exception) { // Whatever is wrong with it: the setup must not be lost. skipcq: KT-W1009
        // Keep the unreadable copy instead of letting the next save overwrite it.
        vault.setAside(KEY_CONFIG)
        problem = "Your saved settings couldn't be read (${e.message ?: e.javaClass.simpleName}), so Argus started empty. " +
            "The old copy was kept; restore a backup to get your setup back."
        Config.empty()
    }

    var alertsEnabled: Boolean
        get() = vault["alerts"].toBoolean()
        set(v) {
            vault["alerts"] = v.toString()
        }

    /** Whether the app asks for a fingerprint or the PIN when it opens. */
    var locked: Boolean
        get() = vault["locked"].toBoolean()
        set(v) {
            vault["locked"] = v.toString()
        }

    /** The size of the text in the terminal. */
    var termSize: Float
        get() = vault["term_size"]?.toFloatOrNull() ?: 12f
        set(v) {
            vault["term_size"] = v.toString()
        }

    /** Whether to look for a new version once a day. */
    var updateCheck: Boolean
        get() = vault["update_check"].toBoolean()
        set(v) {
            vault["update_check"] = v.toString()
        }

    /** When that was last done, in epoch milliseconds. */
    var updateCheckedAt: Long
        get() = vault["update_checked_at"]?.toLongOrNull() ?: 0
        set(v) {
            vault["update_checked_at"] = v.toString()
        }

    /** The version last notified about, so each is announced once. */
    var updateAnnounced: String
        get() = vault["update_announced"].orEmpty()
        set(v) {
            vault["update_announced"] = v
        }

    /** Last known online state per service id, used by the background checker to detect changes. */
    fun lastStates(): Map<String, Boolean> {
        val raw = vault["last_states"] ?: return emptyMap()
        return try {
            val o = JSONObject(raw)
            o.keys().asSequence().associateWith { o.getBoolean(it) }
        } catch (e: JSONException) {
            android.util.Log.w(LOG, "last states are unreadable", e)
            // Only used to detect changes: a bad copy just means one round without change alerts.
            emptyMap()
        }
    }

    fun saveStates(states: Map<String, Boolean>) {
        vault["last_states"] = JSONObject(states as Map<*, *>).toString()
    }

    /** What was wrong at the last look and has been said, by its key and in words. See Rounds. */
    fun lastProblems(): Map<String, String> {
        // Up to version 1.6 only the keys were kept.
        val raw = vault[KEY_PROBLEMS] ?: return vault.getSet(KEY_HEALTH).associateWith { it.substringAfter('/') }
        return try {
            val o = JSONObject(raw)
            o.keys().asSequence().associateWith { o.getString(it) }
        } catch (e: JSONException) {
            android.util.Log.w(LOG, "last problems are unreadable", e)
            emptyMap() // then they are said once more
        }
    }

    fun saveProblems(said: Map<String, String>) {
        vault[KEY_PROBLEMS] = JSONObject(said as Map<*, *>).toString()
        vault.remove(KEY_HEALTH)
    }

    /** What to be silent about, and until when in epoch milliseconds. By a service's ID, or "host:" and a host's. */
    var pauses: Map<String, Long>
        get() = try {
            val o = JSONObject(vault[KEY_PAUSES] ?: "{}")
            o.keys().asSequence().associateWith { o.getLong(it) }
        } catch (_: JSONException) {
            emptyMap()
        } // then nothing is paused
        set(v) {
            vault[KEY_PAUSES] = JSONObject(v as Map<*, *>).toString()
        }

    /** What the agents last reported (see AgentServices.toCache). It holds API keys, so it is only kept in encrypted storage. */
    var agentCache: String?
        get() = encrypted?.get("agent_cache")
        set(v) {
            encrypted?.set("agent_cache", v)
        }

    /** What the agents were last seen to watch (see Eyes.toCache), so the dashboard starts with it. */
    var eyesCache: String?
        get() = encrypted?.get("eyes_cache")
        set(v) {
            encrypted?.set("eyes_cache", v)
        }

    /** The SSH key that this phone made for itself, or null where it can't be kept safe. It is in no backup. */
    @Synchronized
    fun phoneKey(): PhoneKey? {
        val safe = encrypted ?: return null
        return safe[KEY_PHONE]?.let(::PhoneKey) ?: PhoneKey.make().also { safe[KEY_PHONE] = it.private }
    }

    /** Terminals, by ID, whose servers let the phone in with that key. */
    var keyed: Set<String>
        get() = vault.getSet(KEY_KEYED)
        set(v) = vault.setSet(KEY_KEYED, v)

    /** Terminals for which it was offered and not wanted. */
    var unkeyed: Set<String>
        get() = vault.getSet(KEY_UNKEYED)
        set(v) = vault.setSet(KEY_UNKEYED, v)

    /** Networks the services were reached from without a VPN. */
    val homes: Set<String> get() = vault.getSet(KEY_HOMES)

    fun addHome(network: String) {
        val known = homes
        if (network !in known) vault.setSet(KEY_HOMES, known + network)
    }

    /** The services were reached through a VPN before. */
    var vpnWorked: Boolean
        get() = vault[KEY_VPN_WORKED].toBoolean()
        set(v) {
            vault[KEY_VPN_WORKED] = v.toString()
        }

    /** Removes everything, also what earlier versions left. */
    fun erase() {
        vault.clear()
        plain.edit(commit = true) { clear() }
        if (hasOldStore()) context.deleteSharedPreferences(OLD_STORE)
    }

    /** Networks that keys may travel over without HTTPS, because somebody has said that they are theirs. */
    var keyHomes: Set<String>
        get() = vault.getSet(KEY_KEY_HOMES)
        set(v) = vault.setSet(KEY_KEY_HOMES, v)

    /** Networks of which somebody has said that they are not. */
    var keyStrangers: Set<String>
        get() = vault.getSet(KEY_KEY_STRANGERS)
        set(v) = vault.setSet(KEY_KEY_STRANGERS, v)

    fun forgetNetworks() = vault.remove(KEY_HOMES, KEY_VPN_WORKED, KEY_KEY_HOMES, KEY_KEY_STRANGERS)

    fun save(config: Config) {
        vault[KEY_CONFIG] = config.toJson(includeSecrets = isEncrypted).toString()
        if (isEncrypted && hasOldStore()) context.deleteSharedPreferences(OLD_STORE)
    }

    /** What version 1.5 and older wrote. Only the library they used can read it. */
    private fun hasOldStore() = context.getSharedPreferences(OLD_STORE, Context.MODE_PRIVATE).all.isNotEmpty()

    private companion object {
        const val LOG = "Argus"
        const val KEY_CONFIG = "config"
        const val KEY_HOMES = "homes"
        const val KEY_HEALTH = "last_health"
        const val KEY_PROBLEMS = "last_problems"
        const val KEY_PAUSES = "pauses"
        const val KEY_KEY_HOMES = "key_homes"
        const val KEY_KEY_STRANGERS = "key_strangers"
        const val KEY_PHONE = "phone_key"
        const val KEY_KEYED = "keyed"
        const val KEY_UNKEYED = "unkeyed"
        const val KEY_VPN_WORKED = "vpn_worked"
        const val OLD_STORE = "argus_secure"

        // Keystore failures come as many unrelated types (GeneralSecurityException, IOException, ProviderException,
        // vendor RuntimeExceptions), so any of them means "no secure storage" rather than a crash.
        fun openEncrypted(context: Context): Vault? = try {
            Vault.open(context.getSharedPreferences("argus_vault", Context.MODE_PRIVATE))
        } catch (e: Exception) { // skipcq: KT-W1009, KT-W1005
            android.util.Log.w(LOG, "Secure storage unavailable", e)
            null
        }
    }
}
