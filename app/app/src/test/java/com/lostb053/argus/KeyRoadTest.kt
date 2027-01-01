package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Host
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.network.KeyRoad
import com.lostb053.argus.net.network.OpenRoadException
import com.lostb053.argus.net.network.Road
import com.lostb053.argus.net.services.StatusChecker
import com.sun.net.httpserver.HttpServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress
import java.util.concurrent.atomic.AtomicInteger

class KeyRoadTest {
    private val before = KeyRoad.road
    private val asked = AtomicInteger()
    private val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0).apply {
        createContext("/") {
            asked.incrementAndGet()
            it.sendResponseHeaders(200, 2)
            it.responseBody.use { b -> b.write("ok".toByteArray()) }
        }
        start()
    }
    private val base = "http://127.0.0.1:${server.address.port}"

    @After fun stop() {
        KeyRoad.road = before
        server.stop(0)
    }

    @Test fun keysStayHereInANetworkNobodyKnows() {
        for (road in listOf(Road.NEW, Road.OUTSIDE)) {
            KeyRoad.road = { road }
            assertThrows(OpenRoadException::class.java) { StatusChecker.get("$base/api", mapOf("X-Api-Key" to "k")) }
            assertThrows(OpenRoadException::class.java) { StatusChecker.get("$base/api?mode=queue&apikey=k") }
            assertThrows(OpenRoadException::class.java) { StatusChecker.post(base, "{\"params\":[\"token:s\"]}") }
        }
        assertEquals(0, asked.get())
        assertEquals("ok", StatusChecker.get("$base/ping"))
        for (road in listOf(Road.HOME, Road.TUNNEL)) {
            KeyRoad.road = { road }
            assertEquals("ok", StatusChecker.get("$base/api", mapOf("X-Api-Key" to "k")))
        }
    }

    @Test fun noticesANewAddress() {
        fun host(vararg a: String) = Host("h", "PC", a.mapIndexed { i, x -> Address("", x, i) })
        assertFalse(AgentServices.newAddress(host("10.0.0.2", ""), host("http://10.0.0.2/")))
        assertTrue(AgentServices.newAddress(host("10.0.0.2"), host("10.0.0.2", "10.0.0.3")))
        assertFalse(AgentServices.newAddress(host(""), host("10.0.0.3")))
    }
}
