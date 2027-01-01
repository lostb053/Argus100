package com.lostb053.argus

import com.lostb053.argus.net.agent.LoadHistory
import org.json.JSONException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class LoadHistoryTest {
    // The shape of a real argus-agent /v1/history response: local time with an offset and fractions of a second.
    private fun body(from: String) = """
        {"from":"$from","to":"2026-12-22T19:00:00.5+01:00","stepSec":600,"hosts":[
          {"name":"pc","points":[{"at":1000,"cpu":10,"memory":50.5},{"at":1600,"cpu":20,"memory":51},{"at":4000,"cpu":5,"memory":52}]},
          {"name":"server","points":[]}]}
    """.trimIndent()

    @Test fun readsEveryHost() {
        val hosts = LoadHistory.parse(body("2026-12-21T19:00:00.123456789+01:00"))
        assertEquals(setOf("pc", "server"), hosts.keys)
        val pc = hosts.getValue("pc")
        assertEquals(24 * 3600L, pc.to - pc.from)
        assertEquals(50.5, pc.points[0].memory, 0.001)
        // Forty minutes without data break the line.
        assertEquals(listOf(2, 1), pc.runs().map { it.size })
        assertEquals(0, hosts.getValue("server").runs().size)
    }

    @Test fun refusesNonsense() {
        listOf("yesterday", "2026-12-23T19:00:00Z").forEach {
            assertThrows(JSONException::class.java) { LoadHistory.parse(body(it)) }
        }
    }
}
