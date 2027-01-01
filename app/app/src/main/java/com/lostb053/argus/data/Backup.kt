package com.lostb053.argus.data

import org.json.JSONException
import org.json.JSONObject
import java.security.GeneralSecurityException
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

/**
 * Backup file format. With a password the config is AES-256-GCM encrypted (key from PBKDF2), and the
 * GCM tag rejects any corrupted or tampered file. Without one, a SHA-256 checksum guards the content.
 */
object Backup {
    private const val FORMAT = "argus-backup"
    private const val ENCRYPTED = "encrypted"
    private const val ITER = 210_000

    /** For new backups, as in the agent. Older ones with a shorter password can still be restored. */
    const val MIN_PASSWORD = 8

    fun export(config: Config, password: String): String {
        val plain = config.toJson(includeSecrets = true).toString().toByteArray(Charsets.UTF_8)
        val o = JSONObject().put("format", FORMAT).put("version", 1).put("created", System.currentTimeMillis())
        require(password.length >= MIN_PASSWORD) { "Use a password of at least $MIN_PASSWORD characters" }
        run {
            val salt = ByteArray(16).also { SecureRandom().nextBytes(it) }
            val iv = ByteArray(12).also { SecureRandom().nextBytes(it) }
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(Cipher.ENCRYPT_MODE, key(password, salt), GCMParameterSpec(128, iv))
            o.put(ENCRYPTED, true).put("kdf", "PBKDF2WithHmacSHA256").put("iterations", ITER)
                .put("salt", b64(salt)).put("iv", b64(iv)).put("data", b64(c.doFinal(plain)))
        }
        return o.toString(2)
    }

    fun isEncrypted(text: String): Boolean = runCatching { JSONObject(text).optBoolean(ENCRYPTED) }.getOrDefault(false)

    /** Returns the restored config, or throws with a readable message. */
    fun import(text: String, password: String): Config {
        val o = try {
            JSONObject(text)
        } catch (e: JSONException) {
            throw IllegalArgumentException("Not an Argus backup (file is damaged or the wrong file)", e)
        }
        if (o.optString("format") != FORMAT) {
            // Accept an older plain config copied from the clipboard export.
            if (o.has("hosts") && o.has("services")) return Config.fromJson(o)
            throw IllegalArgumentException("Not an Argus backup")
        }
        val plain: ByteArray = if (o.optBoolean(ENCRYPTED)) {
            require(password.isNotEmpty()) { "This backup is password-protected" }
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(
                Cipher.DECRYPT_MODE,
                key(password, unb64(o.getString("salt")), o.optInt("iterations", ITER)),
                GCMParameterSpec(128, unb64(o.getString("iv"))),
            )
            try {
                c.doFinal(unb64(o.getString("data")))
            } catch (e: GeneralSecurityException) {
                throw IllegalArgumentException("Wrong password, or the file is damaged", e)
            }
        } else {
            val data = o.getJSONObject("data").toString().toByteArray(Charsets.UTF_8)
            // org.json keeps key order, so re-serialising an untouched "data" object reproduces the checksummed bytes.
            require(!o.has("sha256") || sha256(data) == o.getString("sha256")) { "Backup checksum mismatch: file is damaged" }
            data
        }
        return Config.fromJson(JSONObject(String(plain, Charsets.UTF_8)))
    }

    private fun key(password: String, salt: ByteArray, iter: Int = ITER) =
        SecretKeySpec(SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(PBEKeySpec(password.toCharArray(), salt, iter, 256)).encoded, "AES")

    private fun sha256(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }
    private fun b64(b: ByteArray): String = Base64.getEncoder().encodeToString(b)
    private fun unb64(s: String): ByteArray = Base64.getMimeDecoder().decode(s)
}
