package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.SshTarget

private const val SERVER = "server"
private const val DESKTOP = "desktop"
private const val LAN = "LAN"

/** A made-up setup that uses every part of a config. */
internal fun sampleConfig() = Config(
    hosts = listOf(
        Host(SERVER, "Server", listOf(Address(LAN, "192.168.1.10", 1), Address("VPN", "10.8.0.2", 2, ssid = "Home"))),
        Host(DESKTOP, "Desktop", listOf(Address(LAN, "192.168.1.20", 1))),
    ),
    services = listOf(
        Service("sonarr", "Sonarr", ServiceType.SONARR, SERVER, port = 8989, path = "/sonarr", apiKey = "secret-key"),
        Service("web", "Website", ServiceType.GENERIC, DESKTOP, scheme = "https", port = 443),
        Service("agent", "Agent", ServiceType.AGENT, SERVER, port = 7780, apiKey = "token", pairing = "c2VjcmV0"),
    ),
    ssh = listOf(SshTarget("t1", "Server", SERVER, 22, "me", "pw", true, "", "AAAAkey")),
    snippets = listOf("uptime"),
)
