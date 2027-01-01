package com.lostb053.argus.data

import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import androidx.core.content.edit
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.util.Base64
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import org.json.JSONArray
import org.json.JSONException

/** Encrypts texts with AES-256-GCM. Each is tied to its name, so one can't be put in the place of another. */
class Encryption(private val key: SecretKey) {
    fun close(name: String, text: String): String {
        val c = Cipher.getInstance(AES_GCM)
        c.init(Cipher.ENCRYPT_MODE, key) // with a new random IV each time
        c.updateAAD(name.toByteArray())
        return Base64.getEncoder().encodeToString(c.iv + c.doFinal(text.toByteArray()))
    }

    /** Throws a [GeneralSecurityException] when it was not closed with this key and name. */
    fun open(name: String, sealed: String): String {
        val b = try {
            Base64.getDecoder().decode(sealed)
        } catch (e: IllegalArgumentException) {
            throw GeneralSecurityException("not a sealed text", e)
        }
        if (b.size < IV + TAG) throw AEADBadTagException("too short")
        val c = Cipher.getInstance(AES_GCM)
        c.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG * 8, b, 0, IV))
        c.updateAAD(name.toByteArray())
        return String(c.doFinal(b, IV, b.size - IV))
    }

    private companion object {
        const val AES_GCM = "AES/GCM/NoPadding"
        const val IV = 12
        const val TAG = 16
    }
}

/** Texts by name in [prefs], encrypted with [seal]. Without one they are kept as they are. */
class Vault(private val prefs: SharedPreferences, private val seal: Encryption?) {
    fun has(name: String): Boolean = prefs.contains(name)

    /** Null when there is none. Throws a [GeneralSecurityException] when it can't be decrypted. */
    fun read(name: String): String? {
        val raw = prefs.all[name]?.toString() ?: return null
        return seal?.open(name, raw) ?: raw
    }

    /** Like [read], for what can be done without. */
    operator fun get(name: String): String? = try {
        read(name)
    } catch (e: GeneralSecurityException) {
        android.util.Log.w("Argus", "$name can't be decrypted", e)
        null
    }

    operator fun set(name: String, text: String?) = prefs.edit { putString(name, text?.let { seal?.close(name, it) ?: it }) }

    fun getSet(name: String): Set<String> = try {
        this[name]?.let { JSONArray(it) }?.let { a -> List(a.length()) { a.getString(it) }.toSet() }.orEmpty()
    } catch (e: JSONException) {
        android.util.Log.w("Argus", "$name is unreadable", e)
        emptySet()
    }

    fun setSet(name: String, texts: Set<String>) = set(name, JSONArray(texts).toString())

    fun remove(vararg names: String) = prefs.edit { names.forEach { remove(it) } }

    /** Removes all texts. The key stays, for the next ones. */
    fun clear() = prefs.edit(commit = true) { prefs.all.keys.filter { it != DATA_KEY }.forEach { remove(it) } }

    /** Puts what can't be read aside, so that the next save doesn't overwrite it. */
    fun setAside(name: String) = prefs.edit(commit = true) { putString("${name}_unreadable", prefs.all[name]?.toString()).remove(name) }

    companion object {
        private const val KEYSTORE = "AndroidKeyStore"
        private const val ALIAS = "argus_store"
        private const val DATA_KEY = "data_key"

        /**
         * The vault in [prefs]. Its key is kept there too, encrypted with one that never leaves the Keystore:
         * that one is slow, and so only used once.
         */
        @Synchronized
        fun open(prefs: SharedPreferences): Vault {
            val outer = Encryption(keystoreKey())
            val saved = prefs.getString(DATA_KEY, null)
            val key = saved?.let { Base64.getDecoder().decode(outer.open(DATA_KEY, it)) }
                ?: KeyGenerator.getInstance("AES").apply { init(256) }.generateKey().encoded.also { new ->
                    val sealed = outer.close(DATA_KEY, Base64.getEncoder().encodeToString(new))
                    prefs.edit(commit = true) { putString(DATA_KEY, sealed) }
                }
            return Vault(prefs, Encryption(SecretKeySpec(key, "AES")))
        }

        private fun keystoreKey(): SecretKey {
            val store = KeyStore.getInstance(KEYSTORE).apply { load(null) }
            (store.getKey(ALIAS, null) as? SecretKey)?.let { return it }
            val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build()
            return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE).apply { init(spec) }.generateKey()
        }
    }
}
