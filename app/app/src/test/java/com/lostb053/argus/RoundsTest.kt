package com.lostb053.argus

import com.lostb053.argus.alerts.Pauses
import com.lostb053.argus.alerts.Rounds
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.Problem
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.net.services.StatusChecker
import java.security.cert.CertificateException
import java.security.cert.CertificateExpiredException
import javax.net.ssl.SSLHandshakeException
import javax.net.ssl.SSLPeerUnverifiedException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class RoundsTest {
    private fun says(vararg problems: Pair<String, String>, paused: Set<String> = emptySet()) =
        Rounds.Said("Home", Report(emptyList(), emptyList(), problems = problems.map { Problem(it.first, it.second) }, paused = paused))

    private val silent = Rounds.Said("Other", null)

    @Test fun oneSilentAgentDoesNotMuteTheOthers() {
        val before = mapOf("b/nas:down" to "nas not reporting")
        val r = Rounds.problems(before, mapOf("a" to says("pc:mem" to "pc memory 95%"), "b" to silent))
        assertEquals(mapOf("a/pc:mem" to "pc memory 95%"), r.fresh)
        assertEquals(emptyMap<String, String>(), r.over)
        // What it said before still holds, and only the second time is it a problem that it can't be read.
        val again = Rounds.problems(r.open, mapOf("a" to says("pc:mem" to "pc memory 95%"), "b" to silent))
        assertEquals(setOf("b/unread"), again.fresh.keys)
        assertEquals(emptySet<String>(), Rounds.problems(again.open, mapOf("a" to says("pc:mem" to "pc memory 95%"), "b" to silent)).fresh.keys)
        val back = Rounds.problems(again.open, mapOf("a" to says(), "b" to says("nas:down" to "nas not reporting")))
        assertEquals(setOf("a/pc:mem", "b/unread"), back.over.keys)
        assertEquals(setOf("b/nas:down"), back.open.keys)
    }

    @Test fun oneMissedReadIsNoNews() {
        val once = Rounds.problems(emptyMap(), mapOf("b" to silent))
        val r = Rounds.problems(once.open, mapOf("b" to says()))
        assertEquals(Rounds.Problems(emptyMap(), emptyMap(), emptyMap()), r)
    }

    @Test fun anAgentThatIsDownIsSaidAsAService() {
        val before = mapOf("b/nas:down" to "nas not reporting", "gone/x" to "x")
        val r = Rounds.problems(before, mapOf("b" to silent.copy(reachable = false)))
        assertEquals(Rounds.Problems(emptyMap(), emptyMap(), mapOf("b/nas:down" to "nas not reporting")), r)
        // That it answers but can't be read is no longer so, and is said anew if it is once the agent is back.
        val unread = Rounds.problems(Rounds.problems(before, mapOf("b" to silent)).open, mapOf("b" to silent)).open
        assertEquals(setOf("b/nas:down", "b/unread"), unread.keys)
        assertEquals(r, Rounds.problems(unread, mapOf("b" to silent.copy(reachable = false))))
    }

    @Test fun eachRecoveryIsSaid() {
        val r = Rounds.problems(mapOf("a/x" to "one", "a/y" to "two"), mapOf("a" to says("y" to "two")))
        assertEquals(mapOf("a/x" to "one"), r.over)
    }

    @Test fun pausedInTheAgent() {
        val before = mapOf("a/nas:disk:/" to "nas / 93% full", "a/service:s1" to "Sonarr is down")
        val r = Rounds.problems(before, mapOf("a" to says(paused = setOf("machine:nas", "service:s1"))))
        assertEquals(Rounds.Problems(emptyMap(), emptyMap(), before), r)
    }

    @Test fun quietServicesAreSaidLater() {
        val r = Rounds.services(mapOf("a" to true, "b" to true, "old" to false), mapOf("a" to false, "b" to false), quiet = setOf("b"), known = setOf("a", "b"))
        assertEquals(Rounds.Services(setOf("a"), emptySet(), mapOf("a" to false, "b" to true)), r)
        assertEquals(setOf("b"), Rounds.services(r.states, mapOf("a" to false, "b" to false), emptySet(), setOf("a", "b")).down)
    }

    @Test fun pausesAndWhatTheyCover() {
        val body = """{"hosts":[],"problems":[{"key":"nas:down","text":"nas not reporting","covers":["service:s1"]}],
            "paused":[{"key":"machine:pc","name":"pc","until":"2027-01-01T00:00:00Z","covers":["service:s2"]}]}"""
        assertEquals(listOf("service:s1"), Agent.reported(body)!!.single().covers)
        val report = Report(emptyList(), emptyList(), problems = Agent.reported(body)!!, paused = setOf("machine:pc", "service:s2"))
        assertEquals(setOf("service:s1", "service:s2"), Rounds.covered(report))
    }

    @Test fun pausingOnThePhone() {
        val s = Service(id = "s", name = "Sonarr", type = ServiceType.SONARR, hostId = "h", port = 8989)
        val p = Pauses.with(mapOf("old" to 5L), Pauses.keyOfHost("h"), 100L, now = 10L)
        assertEquals(mapOf("host:h" to 100L), p)
        assertEquals(100L, Pauses.until(p, s, 99L))
        assertNull(Pauses.until(p, s, 100L))
        assertEquals(emptyMap<String, Long>(), Pauses.with(p, "host:h", null, 10L))
    }

    @Test fun whatIsWrongWithACertificate() {
        assertEquals("has expired", StatusChecker.distrust(SSLHandshakeException("x").apply { initCause(CertificateException(CertificateExpiredException())) }))
        assertEquals("is for another name", StatusChecker.distrust(SSLPeerUnverifiedException("x")))
        assertEquals("isn't from anyone this phone trusts", StatusChecker.distrust(SSLHandshakeException("x").apply { initCause(CertificateException()) }))
        assertNull(StatusChecker.distrust(SSLHandshakeException("handshake failure")))
    }
}
