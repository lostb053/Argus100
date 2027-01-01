package com.lostb053.argus

import com.lostb053.argus.net.agent.DiskHealth
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Rewind
import com.lostb053.argus.ui.overview.byDay
import com.lostb053.argus.ui.overview.marks
import com.lostb053.argus.ui.overview.noted
import com.lostb053.argus.ui.overview.quiet
import com.lostb053.argus.ui.overview.story
import com.lostb053.argus.ui.overview.was
import com.lostb053.argus.ui.overview.whenText
import org.json.JSONException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant
import java.time.ZoneId

class RewindTest {
    /** A day in which a service failed, a container came, and nobody looked for the first two hours. */
    private fun body(from: Long = FROM, eyes: String = EYES, history: String = HISTORY) = """{
        "from":"${Instant.ofEpochSecond(from)}","to":"${Instant.ofEpochSecond(from + Rewind.DAY)}",
        "eyes":[$eyes],
        "events":[
            {"at":${from + 7_200},"key":"agent","kind":"awake","level":"unknown","name":"Argus Agent","host":"","text":"is back"},
            {"at":${from + 40_000},"key":"service:a1","kind":"worse","level":"crit","name":"Sonarr","host":"desktop","text":"down: connection refused"},
            {"at":${from + 40_060},"key":"container:desktop/redis","kind":"update","level":"unknown","name":"redis","host":"desktop","text":"updated to 8.0"},
            {"at":${from + 43_600},"key":"service:a1","kind":"better","level":"ok","name":"Sonarr","host":"desktop","text":"up"},
            {"at":${from + 80_000},"key":"machine:desktop","kind":"restart","level":"unknown","name":"desktop","host":"desktop","text":"restarted"}],
        "blind":[{"from":$from,"to":${from + 7_200}}],
        "steps":[${(0 until 144).joinToString(",") {
        """{"level":"${if (it < 12) {
            "unknown"
        } else if (it in 66..72) {
            "crit"
        } else {
            "ok"
        }}","load":${if (it < 12) "null" else "$it"}}"""
    }}]$history}"""

    private val sonarr = Eye("service:phone1", Eye.SERVICE, "My Sonarr", PC, Level.OK, "up")
    private val new = Eye("service:new", Eye.SERVICE, "New", "", Level.OK, "up")
    private val rewind = Rewind.parse(body()) { if (it == "a1") "phone1" else it }

    private val zone = ZoneId.of("Europe/Berlin")

    @Test fun everythingIsAsItWas() {
        fun then(after: Long) = rewind.at(FROM + after, listOf(sonarr, new)).map { "${it.name}: ${it.level} ${it.note}" }
        assertEquals(
            "the phone's own names and order, then what is gone",
            listOf("My Sonarr: OK up", "New: UNKNOWN nobody remembers", "redis: NONE not watched yet"),
            then(8_000),
        )
        assertEquals(listOf("My Sonarr: CRIT down: connection refused", "New: UNKNOWN nobody remembers", "redis: WARN is unhealthy"), then(41_000))
        assertEquals("taken off the list", "redis: NONE not watched yet", then(60_000)[2])
        assertEquals("nobody looked", "My Sonarr: UNKNOWN nobody was looking", then(100)[0])
        assertFalse(rewind.knows(FROM + 7_199))
        assertTrue(rewind.knows(FROM + 7_200))
    }

    @Test fun whatHappenedTogetherIsOneMoment() {
        assertEquals(listOf(1, 2, 1, 1), rewind.moments.map { it.size })
        assertEquals("service:phone1", rewind.moments[1][0].key)
        assertEquals("Sonarr on desktop", rewind.moments[1][0].title)
        assertEquals(listOf("is back", "down: connection refused", "updated to 8.0", "up again", "restarted"), rewind.events.map { it.says })
        // The latest before that time is always among them.
        assertEquals(listOf(7_200L, 40_000L), rewind.around(FROM, 2).map { it.at - FROM })
        assertEquals(listOf(40_000L, 40_060L), rewind.around(FROM + 40_070, 2).map { it.at - FROM })
        assertEquals(listOf(43_600L, 80_000L), rewind.around(FROM + 90_000, 2).map { it.at - FROM })
        assertEquals("fewer than asked for", 5, rewind.around(FROM + 90_000, 9).size)
    }

    @Test fun theLatestComesFirstOnEachDay() {
        // It is from 13:30 to 13:30 there, so everything after 37,800 seconds was today.
        val days = byDay(rewind.events, rewind.to, zone)
        assertEquals(
            listOf("Today" to listOf(80_000L, 43_600L, 40_060L, 40_000L), "Yesterday" to listOf(7_200L)),
            days.map { (day, those) -> day to those.map { it.at - FROM } },
        )
        assertEquals(emptyList<Any>(), byDay(emptyList(), rewind.to, zone))
        assertEquals("Nothing happened in the last day", quiet(rewind))
    }

    @Test fun theMachinesWereThisBusy() {
        assertEquals(20.0, rewind.loads(FROM + 100).getValue(PC).cpu, 0.0)
        assertEquals(60.0, rewind.loads(FROM + 900).getValue(PC).cpu, 0.0)
        assertTrue("no numbers from that time", rewind.loads(FROM + 40_000).isEmpty())
        assertEquals("a day needs no other request", setOf(PC), rewind.lastDay()?.keys)
        assertNull(Rewind.parse(body(history = "")).lastDay())
    }

    @Test fun severalAgentsAreOne() {
        val other =
            Rewind.parse(body(eyes = """{"key":"service:b7","kind":"service","name":"Radarr","host":"server","was":[{"at":$FROM,"level":"ok","note":"up"}]}"""))
        val both = Rewind.merge(listOf(rewind, other)) ?: error("nothing left")
        assertEquals(listOf("My Sonarr", "redis", "Radarr"), both.at(FROM + 41_000, listOf(sonarr)).map { it.name })
        // Both told of the same machine, and of a service that is another one on this phone.
        assertEquals(listOf("awake", "worse", "worse", "update", "better", "better", "restart"), both.events.map { it.kind })
        assertEquals(144, both.steps.size)
        assertEquals(rewind, Rewind.merge(listOf(rewind)))
        assertNull(Rewind.merge(emptyList()))
    }

    @Test fun anAnswerWithoutTimeIsRefused() {
        assertThrows(JSONException::class.java) {
            Rewind.parse("""{"from":"2026-12-22T12:00:00Z","to":"2026-12-22T12:00:00Z","eyes":[],"events":[],"blind":[],"steps":[]}""")
        }
        assertThrows(JSONException::class.java) { Rewind.parse(body().replace(Regex(""""steps":\[.*]""", RegexOption.DOT_MATCHES_ALL), """"steps":[]}""")) }
    }

    @Test fun itIsToldInWords() {
        fun eye(level: Level, note: String, name: String = "Sonarr", kind: String = Eye.SERVICE) = Eye(name, kind, name, "", level, note)
        val fine = eye(Level.OK, "up")
        assertEquals("All was well", story(listOf(fine), true))
        assertEquals("Argus was asleep", story(listOf(fine), false))
        assertEquals("Sonarr was down", story(listOf(eye(Level.CRIT, "down: connection refused")), true))
        assertEquals("Worth a look", story(listOf(fine, eye(Level.WARN, "83% full", "D:", "disk")), true))
        assertEquals("2 things needed attention", story(listOf(eye(Level.CRIT, "down"), eye(Level.WARN, SICK, "redis", "container")), true))

        mapOf(
            SICK to "was unhealthy", "is failing (SMART)" to "was failing (SMART)", "has 8 unreadable sectors" to "had 8 unreadable sectors",
            "had 3 uncorrectable errors" to "had 3 uncorrectable errors",
            "did not answer: timeout" to "did not answer", "not reporting" to "was not reporting", "memory 93% full" to "was short of memory",
            "94% full, and completely in about 5 days" to "was 94% full",
            "will be full in about 5 days" to "was filling up", "is open to everyone, without a login" to "was open to everyone",
            "has not changed for 3 days" to "had not changed for 3 days",
            "can't be checked: no news" to "couldn't be checked",
        ).forEach { (now, then) -> assertEquals(then, was(now)) }
        assertEquals(listOf("Unhealthy", "8 unreadable sectors", "Down: timeout"), listOf(SICK, "has 8 unreadable sectors", "down: timeout").map(::noted))
    }

    @Test fun timesAreEasyToRead() {
        val now = Instant.parse("2026-12-23T12:30:00Z").epochSecond
        assertEquals("Today at 03:14" to "10h 16m ago", whenText(now - 10 * 3600 - 16 * 60, now, zone))
        assertEquals("Yesterday at 23:30" to "14h 0m ago", whenText(now - 14 * 3600, now, zone))
        assertEquals("Saturday at 13:30" to "4d 0h ago", whenText(now - 4 * Rewind.DAY, now, zone))
        assertEquals("3 December at 13:30" to "20d 0h ago", whenText(now - 20 * Rewind.DAY, now, zone))
        assertEquals("Today at 13:28" to "2m ago", whenText(now - 120, now, zone))

        // The day begins at 13:30 there.
        assertEquals(listOf("18:00", "00:00", "06:00", "12:00"), marks(rewind, zone).map { it.second })
        assertEquals(Instant.parse("2026-12-22T17:00:00Z").epochSecond, marks(rewind, zone)[0].first)
    }

    @Test fun aDiskSaysWhenItIsFull() {
        fun soon(days: Double?) = DiskHealth("D:", 9, 10, 90.0, days).soon
        assertEquals(
            listOf("full in about 5 days", "full in about 1 hour", "full in about 36 hours", "full within the hour", null, null),
            listOf(5.2, 0.04, 1.49, 0.01, 31.0, null).map(::soon),
        )
    }

    private companion object {
        const val PC = "desktop"
        const val SICK = "is unhealthy"
        const val FROM = 1_797_942_600L // 2026-12-22T12:30:00Z
        const val EYES = """{"key":"service:a1","kind":"service","name":"Sonarr","host":"desktop","was":[{"at":$FROM,"level":"ok","note":"up"},{"at":${FROM + 40_000},"level":"crit","note":"down: connection refused"},{"at":${FROM + 43_600},"level":"ok","note":"up"}]},
            {"key":"container:desktop/redis","kind":"container","name":"redis","host":"desktop","was":[{"at":${FROM + 40_000},"level":"warn","note":"is unhealthy"},{"at":${FROM + 50_000},"level":"unknown","note":"","gone":true}]}"""
        val HISTORY = ""","history":{"from":"${Instant.ofEpochSecond(FROM)}","to":"${Instant.ofEpochSecond(FROM + Rewind.DAY)}","stepSec":600,"hosts":[{"name":"desktop","points":[{"at":$FROM,"cpu":20,"memory":50},{"at":${FROM + 600},"cpu":60,"memory":50}]}]}"""
    }
}
