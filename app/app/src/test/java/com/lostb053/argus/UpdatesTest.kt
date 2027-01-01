package com.lostb053.argus

import com.lostb053.argus.net.Updates
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class UpdatesTest {
    @Test fun comparesVersionsByNumber() {
        assertTrue(Updates.isNewer("1.9.0", "v1.10.0"))
        assertTrue(Updates.isNewer("dev", "1.0.0"))
        assertFalse(Updates.isNewer("1.2.3", "1.2.3"))
        assertFalse(Updates.isNewer("2.0.0", "1.9.9"))
        assertFalse(Updates.isNewer("1.0.0", "nightly"))
    }

    @Test fun readsTheLatestVersion() {
        assertEquals("1.4.0", Updates.parseLatest("""{"tag_name":"v1.4.0"}"""))
        assertThrows(IOException::class.java) { Updates.parseLatest("""{"tag_name":"../x"}""") }
        assertThrows(IOException::class.java) { Updates.parseLatest("<html>") }
    }

    @Test fun readsTheChangelog() {
        val notes = Updates.parseChangelog(
            """[
            {"tag_name":"v1.4.0","body":"- One","published_at":"2026-12-24T18:23:17Z"},
            {"tag_name":"v1.4.0-beta","prerelease":true},{"tag_name":"nightly"},
            {"tag_name":"v1.3.0","body":null,"published_at":"2026-12-24T04:35:07Z"}]""",
        )
        assertEquals(listOf("1.4.0" to "- One", "1.3.0" to ""), notes.map { it.version to it.text })
        assertThrows(IOException::class.java) { Updates.parseChangelog("""{"message":"rate limit"}""") }
        assertThrows(IOException::class.java) { Updates.parseChangelog("""[{"tag_name":"v1.4.0","published_at":"soon"}]""") }
    }

    @Test fun findsTheChecksum() {
        val sums = "aa  argus-agent-linux-amd64\nbb *Argus.apk\n"
        assertEquals("bb", Updates.checksum(sums, "Argus.apk"))
        assertThrows(IOException::class.java) { Updates.checksum(sums, "Other.apk") }
    }
}
