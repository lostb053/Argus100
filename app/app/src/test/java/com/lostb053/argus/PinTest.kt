package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.PairingCode
import com.lostb053.argus.net.agent.Pin
import com.lostb053.argus.net.services.StatusChecker
import java.io.IOException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test

/** Runs against a real agent, whose pairing link is in ARGUS_LINK. Without one there is nothing to test. */
class PinTest {
    @Test fun pairsWithARealAgent() {
        val link = System.getenv("ARGUS_LINK").orEmpty()
        assumeTrue(link.isNotBlank())
        val code = requireNotNull(PairingCode.parse(link))
        val at = code.addresses.first().address
        val wrong = "A".repeat(43)
        assertThrows(IOException::class.java) { code.copy(fingerprint = wrong).enter(at, "Other") }
        val (login, why) = code.enter(at, "Test phone")
        assertEquals("", why)
        requireNotNull(login)
        assertNull(code.enter(at, "Again").first)
        val base = "http://$at:${code.port}" // even so, it goes encrypted
        assertNotNull(StatusChecker.get("$base/v1/status", Agent.auth(login.token)))
        assertThrows(IOException::class.java) { StatusChecker.get("$base/v1/status", Agent.auth(Pin.join("x", wrong))) }

        val host = Host("h", "PC", listOf(Address("", at, 1)))
        val agent = Service("a", "Argus Agent", ServiceType.AGENT, "h", "https", code.port, apiKey = login.token)
        fun check(s: Service) = runBlocking { StatusChecker.check(s, host, null, withDetails = false) }
        assertTrue(check(agent).online)
        val other = check(agent.copy(apiKey = Pin.join("x", wrong)))
        assertFalse(other.online)
        assertTrue(other.error.orEmpty(), other.error.orEmpty().contains("another agent"))
        StatusChecker.delete("$base/v1/me", Agent.auth(login.token))
        assertNull(StatusChecker.get("$base/v1/status", Agent.auth(login.token)))
    }
}
