package com.lostb053.argus

import com.jcraft.jsch.JSch
import com.jcraft.jsch.KeyPair
import com.lostb053.argus.ssh.PinnedKeys
import com.lostb053.argus.ssh.PrivateKeyFile
import org.bouncycastle.crypto.params.Ed25519PrivateKeyParameters
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.io.DataOutputStream
import java.security.SecureRandom
import java.util.Base64

class PrivateKeyFileTest {
    private companion object {
        const val TYPE = "ssh-ed25519"
    }

    /** Android gets these classes, because it reports no Java version. A desktop JVM would use its own EdDSA. */
    @Before fun useWhatAndroidUses() {
        JSch.setConfig("keypairgen.eddsa", "com.jcraft.jsch.bc.KeyPairGenEdDSA")
        JSch.setConfig(TYPE, "com.jcraft.jsch.bc.SignatureEd25519")
    }

    private fun bytes(write: DataOutputStream.() -> Unit): ByteArray = ByteArrayOutputStream().also { DataOutputStream(it).write() }.toByteArray()

    private fun DataOutputStream.field(b: ByteArray) {
        writeInt(b.size)
        write(b)
    }
    private fun DataOutputStream.field(s: String) = field(s.toByteArray())

    private fun publicBlob(key: Ed25519PrivateKeyParameters) = bytes {
        field(TYPE)
        field(key.generatePublicKey().encoded)
    }

    /** A new key in the format ssh-keygen writes. With [encrypted] the private part is random, as it looks without the passphrase. */
    private fun keyFile(encrypted: Boolean = false): ByteArray {
        val key = Ed25519PrivateKeyParameters(SecureRandom())
        val public = key.generatePublicKey().encoded
        val secret = bytes {
            writeInt(7)
            writeInt(7)
            field(TYPE)
            field(public)
            field(key.encoded + public)
            field("me@pc")
            var pad = 1
            while (size() % 8 != 0) write(pad++)
        }
        val body = bytes {
            write("openssh-key-v1".toByteArray())
            write(0)
            field(if (encrypted) "aes256-ctr" else "none")
            field(if (encrypted) "bcrypt" else "none")
            field(
                if (encrypted) {
                    bytes {
                        field(ByteArray(16) { 5 })
                        writeInt(16)
                    }
                } else {
                    ByteArray(0)
                },
            )
            writeInt(1)
            field(publicBlob(key))
            field(if (encrypted) ByteArray(144).also { SecureRandom().nextBytes(it) } else secret)
        }
        val label = "OPENSSH PRIVATE KEY"
        return "-----BEGIN $label-----\n${Base64.getMimeEncoder(70, "\n".toByteArray()).encodeToString(body)}\n-----END $label-----\n".toByteArray()
    }

    @Test fun ed25519KeysCanSign() {
        val file = PrivateKeyFile.read(keyFile()) as PrivateKeyFile.Ok
        assertEquals(false, file.encrypted)
        val key = KeyPair.load(JSch(), file.text.toByteArray(), null)
        val data = "hello".toByteArray()
        val verifier = key.verifier
        verifier.update(data)
        assertTrue(verifier.verify(key.getSignature(data)))
    }

    @Test fun noticesPassphrases() {
        assertEquals(true, (PrivateKeyFile.read(keyFile(encrypted = true)) as PrivateKeyFile.Ok).encrypted)
    }

    @Test fun refusesOtherFiles() {
        listOf("", "hello", "$TYPE AAAAC3Nza me@pc").forEach { assertTrue(it, PrivateKeyFile.read(it.toByteArray()) is PrivateKeyFile.Bad) }
        assertTrue(PrivateKeyFile.read(ByteArray(PrivateKeyFile.MAX_BYTES + 1)) is PrivateKeyFile.Bad)
    }

    /** Otherwise a server's other key would be taken for a changed one. */
    @Test fun asksForThePinnedKeyType() {
        val pins = PinnedKeys(Base64.getEncoder().encodeToString(publicBlob(Ed25519PrivateKeyParameters(SecureRandom()))))
        assertEquals(listOf(TYPE), pins.getHostKey("host", null).map { it.type })
        assertEquals(0, pins.getHostKey("host", "ssh-rsa").size)
        assertEquals(0, PinnedKeys("").getHostKey("host", null).size)
    }
}
