package com.lostb053.argus

import com.lostb053.argus.ui.services.LogBit
import com.lostb053.argus.ui.services.LogSearch
import com.lostb053.argus.ui.services.logLines
import com.lostb053.argus.ui.services.logSpans
import java.io.File
import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LogLookTest {
    /** The same lines as in the tests of the agent's window and page. */
    @Test
    fun `a line is taken apart`() {
        val samples = JSONArray(File("../../testdata/log-lines.json").readText())
        for (i in 0 until samples.length()) {
            val line = samples.getJSONObject(i).getString("line")
            val parts = samples.getJSONObject(i).getJSONArray("parts")
            val spans = logSpans(line)
            assertEquals(line, spans.joinToString("") { line.substring(it.start, it.end) })
            assertEquals(
                List(parts.length()) { parts.getString(it) },
                spans.filter { it.bit != LogBit.TEXT }.map { "${it.bit.name.lowercase()} ${line.substring(it.start, it.end)}" },
            )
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
