package com.lostb053.argus.ssh

import com.jcraft.jsch.ChannelExec
import com.jcraft.jsch.Identity
import com.jcraft.jsch.JSch
import com.jcraft.jsch.JSchException
import com.jcraft.jsch.KeyPair
import com.jcraft.jsch.Session
import java.io.ByteArrayOutputStream
import java.util.Base64

/** The SSH key that this phone made for itself. The [private] half never leaves it, not even in a backup. */
class PhoneKey(val private: String) {
    /** The other half, as it is written in authorized_keys: its type and the key. */
    val public: String = KeyPair.load(JSch(), private.toByteArray(), null).let { pair ->
        "ecdsa-sha2-nistp256 ${Base64.getEncoder().encodeToString(pair.publicKeyBlob)}".also { pair.dispose() }
    }

    /** A line for authorized_keys that says which [phone] it belongs to. */
    fun line(phone: String): String = "$public argus-phone ${phone.filterNot(Char::isISOControl)}"

    companion object {
        private const val BITS = 256

        fun make(): PhoneKey {
            val pair = KeyPair.genKeyPair(JSch(), KeyPair.ECDSA, BITS)
            val pem = ByteArrayOutputStream().also(pair::writePrivateKey).toString("UTF-8")
            pair.dispose()
            return PhoneKey(pem)
        }
    }
}

/** An identity that notices when a server takes it: only then is it asked to sign. */
internal class Noticed(private val key: Identity, private val onUse: () -> Unit) : Identity by key {
    override fun getSignature(data: ByteArray): ByteArray = key.getSignature(data).also { onUse() }
    override fun getSignature(data: ByteArray, alg: String): ByteArray = key.getSignature(data, alg).also { onUse() }
}

/** The identity in this private key. Throws when it can't be used with this passphrase. */
internal fun identity(name: String, private: String, passphrase: String): Identity {
    val jsch = JSch()
    jsch.addIdentity(name, private.trim().toByteArray(), null, passphrase.takeIf { it.isNotEmpty() }?.toByteArray())
    val key = jsch.identityRepository.identities.last()
    if (key.isEncrypted) throw JSchException("it needs its passphrase")
    return key
}

private const val ADDED = "argus-key-added"
private const val ADD_MILLIS = 15_000L

/** Adds [line] to the keys that may log in as this user, unless its key is there. */
internal fun addKeyScript(line: String): String {
    fun quote(s: String) = "'" + s.replace("'", "'\\''") + "'"
    val key = line.split(" ")[1]
    val script = """
        set -e
        umask 077
        f="${'$'}HOME/.ssh/authorized_keys"
        mkdir -p "${'$'}HOME/.ssh"
        [ -e "${'$'}f" ] || : > "${'$'}f"
        if ! grep -qF ${quote(key)} "${'$'}f"; then
          if [ -n "${'$'}(tail -c 1 "${'$'}f")" ]; then echo >> "${'$'}f"; fi
          printf '%s\n' ${quote(line)} >> "${'$'}f"
        fi
        echo $ADDED
    """.trimIndent()
    return "exec /bin/sh -c " + quote(script)
}

/** Has the server at the other end of [session] let this key in from now on. Returns what went wrong, or null. */
internal fun addKey(session: Session, line: String): String? {
    val ch = session.openChannel("exec") as ChannelExec
    val said = ByteArrayOutputStream()
    try {
        ch.setCommand(addKeyScript(line))
        ch.setErrStream(said, true)
        ch.outputStream = said
        ch.connect(ADD_MILLIS.toInt())
        val end = System.currentTimeMillis() + ADD_MILLIS
        while (!ch.isClosed && System.currentTimeMillis() < end) Thread.sleep(50)
    } finally {
        ch.disconnect()
    }
    val text = said.toString("UTF-8").trim()
    return if (ADDED in text) null else text.lines().last().ifBlank { "the server doesn't allow that" }
}
