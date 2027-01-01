package com.lostb053.argus

import com.lostb053.argus.data.Encryption
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.security.GeneralSecurityException
import javax.crypto.spec.SecretKeySpec

class EncryptionTest {
    private fun seal(first: Int) = Encryption(SecretKeySpec(ByteArray(32) { (it + first).toByte() }, "AES"))

    @Test
    fun opensWhatItClosed() {
        for (text in listOf("", "key", "{\"name\":\"Grün 🦚\"}", "x".repeat(300_000))) assertEquals(text, seal(1).open(NAME, seal(1).close(NAME, text)))
    }

    @Test
    fun neverLooksTheSameTwice() {
        val one = seal(1).close(NAME, TEXT)
        assertNotEquals(one, seal(1).close(NAME, TEXT))
        assertFalse(TEXT in one)
    }

    @Test
    fun refusesWhatIsNotItsOwn() {
        val sealed = seal(1).close(NAME, TEXT)
        val changed = (if (sealed[20] == 'A') 'B' else 'A').let { sealed.replaceRange(20, 21, it.toString()) }
        for (attempt in listOf<() -> String>(
            { seal(2).open(NAME, sealed) },
            { seal(1).open("homes", sealed) },
            { seal(1).open(NAME, changed) },
            { seal(1).open(NAME, sealed.take(12)) },
            { seal(1).open(NAME, "not sealed at all") },
            { seal(1).open(NAME, "") },
        )) {
            assertThrows(GeneralSecurityException::class.java) { attempt() }
        }
    }

    private companion object {
        const val NAME = "config"
        const val TEXT = "secret"
    }
}
