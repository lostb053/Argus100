package com.lostb053.argus

import com.lostb053.argus.data.Backup
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class BackupTest {
    private fun sample() = sampleConfig()

    @Test fun roundTripKeepsEverything() {
        val c = sample()
        val text = Backup.export(c, "hunter22")
        assertTrue(Backup.isEncrypted(text))
        val back = Backup.import(text, "hunter22")
        assertEquals(c.toJson().toString(), back.toJson().toString())
        assertEquals("secret-key", back.services.first().apiKey)
        assertEquals("AAAAkey", back.ssh.first().hostKey)
    }

    @Test fun secretsAreNotInPlaintext() {
        val text = Backup.export(sample(), "hunter22")
        assertTrue(!text.contains("secret-key"))
    }

    @Test fun wrongPasswordIsRejected() {
        val text = Backup.export(sample(), "hunter22")
        assertThrows(IllegalArgumentException::class.java) { Backup.import(text, "hunter23") }
    }

    @Test fun corruptedDataIsRejected() {
        val o = JSONObject(Backup.export(sample(), "hunter22"))
        val data = o.getString("data")
        val flipped = (if (data[10] == 'A') 'B' else 'A')
        o.put("data", data.substring(0, 10) + flipped + data.substring(11))
        assertThrows(IllegalArgumentException::class.java) { Backup.import(o.toString(), "hunter22") }
    }

    @Test fun truncatedFileIsRejected() {
        val text = Backup.export(sample(), "hunter22")
        assertThrows(IllegalArgumentException::class.java) { Backup.import(text.take(text.length / 2), "hunter22") }
    }

    @Test fun shortPasswordIsRefused() {
        assertThrows(IllegalArgumentException::class.java) { Backup.export(sample(), "1234567") }
    }

    @Test fun legacyPlainConfigStillImports() {
        val c = sample()
        val back = Backup.import(c.toJson().toString(), "")
        assertEquals(c.services.size, back.services.size)
    }

    private fun plainBackup(data: JSONObject, sha: String, format: String = "argus-backup") =
        JSONObject().put("format", format).put("version", 1).put("data", data).put("sha256", sha).toString(2)

    private fun sha256(s: String) = java.security.MessageDigest.getInstance("SHA-256")
        .digest(s.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }

    @Test fun unencryptedBackupWithMatchingChecksumImports() {
        val data = sample().toJson()
        val back = Backup.import(plainBackup(data, sha256(data.toString())), "")
        assertEquals(data.toString(), back.toJson().toString())
    }

    @Test fun unencryptedBackupWithWrongChecksumIsRejected() {
        val data = sample().toJson()
        val sha = sha256(data.toString())
        data.getJSONArray("services").getJSONObject(0).put("port", 1)
        assertThrows(IllegalArgumentException::class.java) { Backup.import(plainBackup(data, sha), "") }
    }

    @Test fun plainBackupsImport() {
        val data = sample().toJson()
        val back = Backup.import(plainBackup(data, sha256(data.toString())), "")
        assertEquals(data.toString(), back.toJson().toString())
    }
}
