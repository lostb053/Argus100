package com.lostb053.argus

import com.lostb053.argus.net.agent.Check
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.ui.services.every
import com.lostb053.argus.ui.services.facts
import com.lostb053.argus.ui.services.where
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant
import java.time.ZoneOffset

private const val PHOTOS = "photos.example.com"

class CheckTest {
    // As argus-agent sends them with GET /v1/status.
    private val checks = Check.parse(
        """{"checks":[
        {"id":"c1","kind":"login","name":"Photos","url":"https://$PHOTOS/","by":"auth.example.com","level":"crit","note":"is open to everyone, without a login","checkedAt":"2026-12-23T19:00:00.123456789+01:00"},
        {"id":"c2","kind":"backup","name":"Vault","host":"server","path":"/srv/vault","hours":24,"newest":{"name":"vault.tar","modified":"2026-12-23T06:00:00Z"},"level":"ok","note":"up to date"},
        {"id":"c3","kind":"backup","name":"New","host":"server","path":"/srv/new","hours":36,"level":"sideways","note":"not checked yet"}]}""",
    )
    private val now = Instant.parse("2026-12-23T18:05:00Z")

    @Test fun readsWhatTheAgentFound() {
        assertEquals(listOf("check:c1", "check:c2", "check:c3"), checks.map { it.key })
        assertEquals(listOf(Eye.LOGIN, Eye.BACKUP, Eye.BACKUP), checks.map { it.kind })
        assertEquals(listOf(Level.CRIT, Level.OK, Level.UNKNOWN), checks.map { it.level })
        assertEquals(listOf(Instant.parse("2026-12-23T18:00:00.123456789Z"), null, null), checks.map { it.checkedAt })
        assertEquals(Instant.parse("2026-12-23T06:00:00Z"), checks[1].newestAt)
        assertTrue("an agent before 1.2", Check.parse("{}").isEmpty())
    }

    @Test fun knowsHowSoonTheNextIsDue() {
        assertEquals(0.5f, checks[1].over(now), 0.01f)
        assertEquals("long overdue", 1f, checks[1].over(now.plusSeconds(90_000)), 0f)
        assertEquals("a clock that is ahead", 0f, checks[1].over(now.minusSeconds(90_000)), 0f)
        assertEquals("nothing came yet", 1f, checks[2].over(now), 0f)
    }

    @Test fun saysItInWords() {
        assertEquals(listOf(PHOTOS, "Last one 12h 5m ago", "/srv/new"), checks.map { where(it, now) })
        assertEquals(listOf("Address" to PHOTOS, "Login at" to "auth.example.com", "Checked" to "5m ago"), facts(checks[0], now, ZoneOffset.UTC))
        assertEquals(
            listOf("Folder" to "server · /srv/vault", "Newest file" to "vault.tar", "From" to "Today at 06:00", "Has to come" to "every day"),
            facts(checks[1], now, ZoneOffset.UTC),
        )
        assertEquals(listOf("Folder" to "server · /srv/new", "Has to come" to "every 36 hours"), facts(checks[2], now, ZoneOffset.UTC))
        assertEquals(
            "a login of its own needs no word",
            listOf("Address"),
            facts(checks[0].copy(by = PHOTOS, checkedAt = null), now, ZoneOffset.UTC).map { it.first },
        )
        assertEquals(listOf("every hour", "every week", "every month"), listOf(1, 168, 744).map(::every))
    }
}
