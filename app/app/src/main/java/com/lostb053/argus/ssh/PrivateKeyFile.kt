package com.lostb053.argus.ssh

import com.jcraft.jsch.JSch
import com.jcraft.jsch.JSchException
import com.jcraft.jsch.KeyPair

/** What a picked private key file turned out to be. */
sealed interface PrivateKeyFile {
    /** [encrypted] keys need their passphrase to log in. */
    data class Ok(val text: String, val encrypted: Boolean) : PrivateKeyFile
    data class Bad(val why: String) : PrivateKeyFile

    companion object {
        /** Far more than any key needs, so a wrong pick isn't read whole. */
        const val MAX_BYTES = 64 * 1024

        /** Checks the content of a file picked as a private key: PEM, OpenSSH or PuTTY. */
        fun read(bytes: ByteArray): PrivateKeyFile {
            if (bytes.size > MAX_BYTES) return Bad("That file is too big to be a private key")
            val text = bytes.decodeToString().trim()
            if (text.startsWith("ssh-") || text.startsWith("ecdsa-")) return Bad("That is the public key. Pick the file without .pub")
            return try {
                val pair = KeyPair.load(JSch(), text.toByteArray(), null)
                Ok(text, pair.isEncrypted).also { pair.dispose() }
            } catch (_: JSchException) {
                Bad("That is not a private key")
            }
        }
    }
}
