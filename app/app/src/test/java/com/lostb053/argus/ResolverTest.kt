package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Host
import com.lostb053.argus.net.network.Resolver
import org.junit.Assert.assertEquals
import org.junit.Test

class ResolverTest {
    private val host = Host(
        "pc",
        "PC",
        listOf(
            Address("VPN", "10.8.0.4", 2),
            Address("Home LAN", "192.168.1.1", 1),
            Address("Home Wi-Fi", "192.168.0.21", 3, ssid = "HomeNet"),
            Address("Blank", " ", 0),
        ),
    )

    private fun order(ssid: String?) = Resolver.ordered(host, ssid).map { it.label }

    @Test fun onHomeWifiTheWifiAddressComesFirst() = assertEquals(listOf("Home Wi-Fi", "Home LAN", "VPN"), order("homenet"))

    @Test fun elsewhereWifiBoundAddressesGoLast() = assertEquals(listOf("Home LAN", "VPN", "Home Wi-Fi"), order("Cafe"))

    @Test fun unknownWifiFallsBackToPriority() = assertEquals(listOf("Home LAN", "VPN", "Home Wi-Fi"), order(null))

    @Test fun stripHostHandlesPastedUrls() {
        assertEquals("server.lan", Resolver.stripHost("http://server.lan:8096/web"))
        assertEquals("192.168.1.2", Resolver.stripHost(" 192.168.1.2 "))
        assertEquals("fe80::1", Resolver.stripHost("[fe80::1]:22"))
    }
}
