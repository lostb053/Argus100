package com.lostb053.argus

import com.lostb053.argus.net.agent.Agent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentTest {
    // Trimmed from a real argus-agent /v1/status response.
    private val body = """
        {"agent":{"version":"a1b2c3d","startedAt":"2026-12-18T22:10:30Z"},
         "hosts":[
          {"name":"pc","source":"local","ok":true,"collectedAt":"2026-12-18T22:10:31Z","lastOkAt":"2026-12-18T22:10:31Z","durationMs":2215,
           "host":{"hostname":"DESKTOP","os":"windows","platform":"Microsoft Windows 11 Pro 26H2","kernel":"10.0","uptimeSec":722994},
           "cpu":{"cores":12,"percent":46.2,"perCore":[54.5,45.5]},
           "memory":{"total":33685835776,"used":20832120832,"available":12853714944,"usedPercent":61.8,"swapTotal":0,"swapUsed":0},
           "disks":[{"mount":"C:","device":"C:","fs":"NTFS","total":213642113024,"used":163778609152,"free":49863503872,"usedPercent":76.7},
                    {"mount":"F:","device":"F:","fs":"NTFS","total":1000186310656,"used":930000000000,"free":70186310656,"usedPercent":93.0}]},
          {"name":"server","source":"ssh","ok":false,"error":"dial: i/o timeout","collectedAt":"2026-12-18T22:11:00Z","lastOkAt":"2026-12-18T22:10:31Z","durationMs":5000,
           "host":{"hostname":"debian","os":"linux","platform":"Debian GNU/Linux 13 (trixie)","uptimeSec":1714204,"load":[0.02,0.02,0]},
           "cpu":{"cores":4,"percent":10.1,"perCore":[23.9,3.9,6,5.9]},
           "memory":{"total":12427821056,"used":11800000000,"available":627821056,"usedPercent":95.0},
           "disks":[{"mount":"/","total":245786816512,"used":49476661248,"usedPercent":99.0}]}
         ]}
    """.trimIndent()

    @Test fun parsesBothHosts() {
        val hosts = Agent.parse(body)
        assertEquals(listOf("pc", "server"), hosts.map { it.name })
        val pc = hosts[0]
        assertTrue(pc.ok)
        assertEquals("local", pc.source)
        assertEquals(46.2, pc.cpuPercent ?: -1.0, 0.001)
        assertEquals(12, pc.cores)
        assertEquals(61.8, pc.memPercent ?: -1.0, 0.001)
        assertEquals(listOf("C:", "F:"), pc.disks.map { it.mount })
        assertNull(pc.error)
        val server = hosts[1]
        assertFalse(server.ok)
        assertEquals("dial: i/o timeout", server.error)
        assertTrue(server.hasData) // stale numbers are kept
    }

    @Test fun problemsSkipStaleNumbers() {
        val p = Agent.problems(Agent.parse(body))
        // pc: F: at 93%. server: not reporting, and its stale 95% RAM / 99% disk must not alert.
        assertEquals(setOf("pc:disk:F:", "server:down"), p.keys)
    }

    @Test fun emptyOrPartialBody() {
        assertTrue(Agent.parse("{}").isEmpty())
        val h = Agent.parse("""{"hosts":[{"name":"x","ok":false}]}""").single()
        assertNull(h.cpuPercent)
        assertFalse(h.hasData)
    }

    @Test fun uptimeText() {
        assertEquals("19d 20h", Agent.uptimeText(1714204))
        assertEquals("2h 5m", Agent.uptimeText(7500))
        assertEquals("3m", Agent.uptimeText(200))
    }

    @Test fun readsContainers() {
        val units = Agent.parse(
            """{"hosts":[{"name":"pc","ok":true,"units":[
              {"kind":"docker","name":"web","state":"running","detail":"Up 2 hours","up":true,"image":"nginx:alpine","project":"site","ports":["8080→80/tcp","8443→443/tcp"],"cpuPercent":0,"memory":5242880},
              {"kind":"docker","name":"old","state":"exited","detail":"Exited (0) 3 days ago","up":false},
              {"kind":"systemd","name":"nginx","state":"active","up":true}]}]}""",
        ).single().units
        assertEquals(listOf(true, true, false), units.map { it.container })
        assertEquals("site · nginx:alpine", units[0].origin)
        assertEquals("Up 2 hours · CPU %.1f%% · RAM %.1f MB · 8080→80/tcp, 8443→443/tcp".format(0.0, 5.0), units[0].facts)
        assertEquals("Exited (0) 3 days ago", units[1].facts)
        assertEquals("", units[1].origin)
    }
}
