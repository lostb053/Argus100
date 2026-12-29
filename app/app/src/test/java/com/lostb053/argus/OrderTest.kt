package com.lostb053.argus

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Part
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.data.arranged
import com.lostb053.argus.data.orderAfterMove
import com.lostb053.argus.data.orderNeighbour
import com.lostb053.argus.data.parts
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class OrderTest {
    private companion object {
        const val SERVER = "server"
        const val DESKTOP = "desktop"
        const val A = "s:a"
        const val B = "s:b"
        const val C = "s:c"
    }

    private fun service(id: String, host: String) = Service(id, id, ServiceType.GENERIC, host, port = 80)

    private val cfg = sampleConfig().copy(services = listOf(service("a", SERVER), service("x", DESKTOP), service("b", SERVER), service("c", SERVER)))

    private fun Config.move(key: String, target: String) = copy(order = orderAfterMove(key, target).orEmpty()).arranged()

    @Test fun movesAServiceWithinItsHost() {
        assertEquals(listOf("c", "x", "a", "b"), cfg.move(C, A).services.map { it.id })
        assertEquals(listOf("b", "x", "c", "a"), cfg.move(A, C).services.map { it.id })
    }

    @Test fun movesHosts() {
        val moved = cfg.move("h:desktop", "h:server")
        assertEquals(listOf(DESKTOP, SERVER), moved.hosts.map { it.id })
        assertEquals(cfg.services, moved.services)
    }

    @Test fun movesPartsOfTheDashboard() {
        assertEquals(Part.entries.toList(), cfg.parts())
        val moved = cfg.move("p:machines", "p:now")
        assertEquals(listOf(Part.MACHINES, Part.NOW, Part.SERVICES), moved.parts().take(3))
        assertEquals(cfg.services, moved.services)
        assertNull(cfg.orderAfterMove("p:now", "h:server"))
    }

    @Test fun differentKindsAndHostsDoNotMix() {
        assertNull(cfg.orderAfterMove(A, "s:x"))
        assertNull(cfg.orderAfterMove(A, "h:server"))
        assertNull(cfg.orderAfterMove(A, A))
    }

    @Test fun neighboursStopAtTheEnds() {
        assertEquals(B, cfg.orderNeighbour(A, 1))
        assertNull(cfg.orderNeighbour(A, -1))
        assertNull(cfg.orderNeighbour(C, 1))
    }

    @Test fun newOnesComeLastAndHiddenOnesKeepTheirPlace() {
        val moved = cfg.move(C, A)
        assertEquals("new", moved.copy(services = moved.services + service("new", SERVER)).arranged().services.last().id)
        val hidden = moved.copy(services = moved.services.filter { it.id != "b" })
        assertTrue(B in hidden.orderAfterMove(A, C).orEmpty())
    }

    @Test fun orderIsSaved() {
        val moved = cfg.move(C, A)
        assertEquals(moved, Config.fromJson(moved.toJson()))
    }
}
