package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.net.services.ServiceStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AwayTest {
    private fun judge(
        answered: Boolean = false,
        online: Boolean = true,
        vpn: Boolean = false,
        home: Boolean = false,
        vpnWorked: Boolean = false,
        allowed: Boolean = true,
    ) = Away.judge(answered, online, vpn, home, vpnWorked, allowed)

    @Test fun silenceIsOnlyAnAlarmWhereSomethingShouldAnswer() {
        assertNull(judge(answered = true, online = true))
        assertNull("at home", judge(home = true, vpnWorked = true))
        assertNull("through the VPN", judge(vpn = true, vpnWorked = true))
        assertEquals(Away.OFFLINE, judge(online = false, vpn = true))
        assertEquals(Away.VPN_OFF, judge(vpnWorked = true))
        assertEquals(Away.ELSEWHERE, judge())
    }

    @Test fun blamesAndroidOnlyWhenThatIsWhatIsInTheWay() {
        assertEquals("not everything is down", Away.NOT_ALLOWED, judge(home = true, allowed = false))
        assertEquals(Away.NOT_ALLOWED, judge(vpn = true, vpnWorked = true, allowed = false))
        assertEquals(Away.OFFLINE, judge(online = false, allowed = false))
        assertNull("reached through the VPN", judge(answered = true, vpn = true, allowed = false))
        assertTrue(Away.looksAtHome(cfg))
        assertFalse(Away.looksAtHome(cfg.copy(hosts = cfg.hosts.drop(1))))
    }

    @Test fun knowsAddressesThatOnlyWorkAtHome() {
        listOf("192.168.1.10", "10.8.0.2", "172.16.0.1", "172.31.255.1", "100.64.0.1", "100.127.1.1", "169.254.1.1", "server", "http://nas.local:8080/", "pc.lan", "box.home.arpa", "pc.tail1234.ts.net", "[fd12:3456::1]:80", "[fe80::1]")
            .forEach { assertTrue(it, Away.isPrivate(it)) }
        listOf("example.com", "https://music.example.com/", "8.8.8.8", "172.32.0.1", "100.128.0.1", "192.169.0.1", "[2001:db8::1]:80", "10.example.com")
            .forEach { assertFalse(it, Away.isPrivate(it)) }
    }

    private val cfg = Config(
        hosts = listOf(
            Host("pc", "PC", listOf(Address("LAN", "192.168.1.20", 1), Address("VPN", "10.8.0.2", 2))),
            Host("cloud", "Cloud", listOf(Address("", "example.com", 1))),
        ),
        services = listOf(
            Service(MUSIC, "Music", ServiceType.GENERIC, "pc", port = 4533),
            Service(AGENT, "Agent", ServiceType.AGENT, "pc", port = 7780),
            Service("site", "Site", ServiceType.GENERIC, "cloud", scheme = "https", port = 443),
        ),
        ssh = emptyList(),
    )
    private val down = ServiceStatus(false, error = "Connect")

    @Test fun aPublicSiteSaysNothingAboutHome() {
        val st = mapOf(MUSIC to down, AGENT to down, "site" to ServiceStatus(true))
        assertFalse(Away.answered(cfg, st))
        assertTrue(Away.answered(cfg, st + (AGENT to ServiceStatus(true))))
        // A proxy that only says 502 is at home all the same.
        assertTrue(Away.answered(cfg, st + (AGENT to ServiceStatus(false, httpCode = 502, error = "error 502"))))
        assertTrue("nothing at home to miss", Away.answered(cfg.copy(services = cfg.services.takeLast(1)), mapOf("site" to down)))
    }

    @Test fun hidesOnlyWhatIsAtHome() {
        val st = mapOf(MUSIC to down, AGENT to down, "site" to down)
        val seen = Away.hide(Away.VPN_OFF, cfg, st)
        assertEquals(mapOf(MUSIC to true, AGENT to true, "site" to false), seen.mapValues { it.value.hidden })
        assertNull(seen.getValue(MUSIC).error)
        assertTrue("offline, nothing can be told", Away.hide(Away.OFFLINE, cfg, st).values.all { it.hidden })
        assertEquals(st, Away.hide(null, cfg, st))
    }

    private companion object {
        const val MUSIC = "music"
        const val AGENT = "agent"
    }
}
