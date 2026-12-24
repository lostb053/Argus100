package com.lostb053.argus

import com.lostb053.argus.ui.LogBit
import com.lostb053.argus.ui.LogSearch
import com.lostb053.argus.ui.logLines
import com.lostb053.argus.ui.logSpans
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LogLookTest {
    /** The same lines as in the tests of the agent's window. */
    @Test
    fun `a line is taken apart`() {
        mapOf(
            "2026-12-24 02:41:07.4|Warn|Request to http://10.0.0.2:9696/a timed out" to "TIME 2026-12-24 02:41:07.4|WARNING Warn|ADDRESS http://10.0.0.2:9696/a",
            "time=\"2026-12-24T02:41:07Z\" level=error msg=\"no route\"" to "QUOTE \"|TIME 2026-12-24T02:41:07Z|QUOTE \"|BAD error|QUOTE \"no route\"",
            "Dec  4 02:41:07 box app[12]: from 192.168.1.20:5123" to "TIME Dec  4 02:41:07|ADDRESS 192.168.1.20:5123",
            "10.0.0.9 - - [24/Dec/2026:02:41:07 +0100] \"GET / HTTP/1.1\" 200" to "ADDRESS 10.0.0.9|TIME 24/Dec/2026:02:41:07 +0100|QUOTE \"GET / HTTP/1.1\"",
            "[INF] listening on fe80::1c2:3 and 2001:db8:0:0:0:0:0:1" to "INFO INF|ADDRESS fe80::1c2:3|ADDRESS 2001:db8:0:0:0:0:0:1",
            "v4.0.10.2544 found 0 errors in information.txt, 300.1.1.1" to "",
            "" to "",
        ).forEach { (line, parts) ->
            val spans = logSpans(line)
            assertEquals(line, spans.joinToString("") { line.substring(it.start, it.end) })
            assertEquals(parts, spans.filter { it.bit != LogBit.TEXT }.joinToString("|") { "${it.bit} ${line.substring(it.start, it.end)}" })
        }
    }

    @Test
    fun `every line has its own shade, but a trace that of its error`() {
        val lines = logLines("one\ntwo Error\n  at a\n  at b\nthree\n", null)
        val first = lines[0].shaded
        assertEquals(listOf(first, !first, !first, !first, first), lines.map { it.shaded })
        assertEquals(listOf(LogBit.TEXT, LogBit.BAD, LogBit.BAD, LogBit.BAD, LogBit.TEXT), lines.map { it.weight })
    }

    @Test
    fun `words are taken as they are, patterns are not`() {
        val log = "took 5 ms (a.b)\nstatus 503\nstatus 200"
        fun found(s: LogSearch) = logLines(log, s.regex()).map { it.text }
        assertEquals(listOf("took 5 ms (a.b)"), found(LogSearch("(A.B)")))
        assertEquals(emptyList<String>(), found(LogSearch("5\\d\\d")))
        assertEquals(listOf("status 503"), found(LogSearch("5\\d\\d", pattern = true)))
        assertNull(LogSearch("  ", pattern = true).regex())
        assertTrue(runCatching { LogSearch("(", pattern = true).regex() }.isFailure)
        val hit = logLines(log, LogSearch("503").regex()).single().spans.single { it.found }
        assertEquals(7 to 10, hit.start to hit.end)
    }
}
