package com.lostb053.argus

import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.ui.overview.headline
import com.lostb053.argus.ui.overview.subline
import com.lostb053.argus.ui.overview.tally
import com.lostb053.argus.ui.settings.named
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class EyesTest {
    // Trimmed from a real argus-agent /v1/status response.
    private val body = """{"eyes":[
        {"key":"service:navi","kind":"service","name":"Navidrome","host":"Server","level":"crit","note":"down: refused"},
        {"key":"pc:machine","kind":"machine","name":"pc","host":"pc","level":"ok","note":"reporting"},
        {"key":"pc:disk:C:","kind":"disk","name":"C:","host":"pc","level":"warn","note":"will be full in about 5 days"},
        {"key":"pc:unit:web","kind":"container","name":"web","host":"pc","level":"sideways","note":"running"}]}"""

    @Test fun readsWhatTheAgentWatches() {
        val eyes = Eyes.parse(body)
        assertEquals(listOf(Level.CRIT, Level.OK, Level.WARN, Level.UNKNOWN), eyes.map { it.level })
        assertEquals(listOf("Navidrome on Server", "pc", "C: on pc", "web on pc"), eyes.map { it.title })
        assertEquals(listOf(0, 1, 1, 2), eyes.map { it.side })
        assertTrue("an agent before 1.2", Eyes.parse("{}").isEmpty())
    }

    @Test fun showsServicesAsThePhoneSeesThem() {
        val cfg = sampleConfig()
        val agent = Eyes.parse(body)
        val status = mapOf("sonarr" to ServiceStatus(true), "web" to ServiceStatus(false, error = "Connect"), "agent" to ServiceStatus(false, hidden = true))
        // Two agents that watch the same machine show it once.
        val eyes = Eyes.all(cfg, status, listOf(agent, agent))
        assertEquals(listOf("service:sonarr", "service:web", "service:agent", "pc:machine", "pc:disk:C:", "pc:unit:web"), eyes.map { it.key })
        assertEquals(listOf(Level.OK, Level.CRIT, Level.UNKNOWN), eyes.take(3).map { it.level })
        assertEquals(listOf("up", "down: Connect", "can't be seen from here"), eyes.take(3).map { it.note })
    }

    @Test fun saysWhenAnAgentNoLongerKnowsThisPhone() {
        val cfg = sampleConfig()
        val status = cfg.services.associate { it.id to ServiceStatus(true) } + ("agent" to ServiceStatus(true, details = listOf("status" to Eyes.STRANGER)))
        val eyes = Eyes.all(cfg, status, emptyList())
        assertEquals(listOf(Level.WARN to Eyes.STRANGER), eyes.filter { it.trouble }.map { it.level to it.note })
        assertEquals("1 thing needs your attention" to "all ${eyes.size} services up", headline(eyes) to subline(eyes))
        val rest = eyes.map { if (it.trouble) it else it.copy(level = Level.CRIT) }
        assertEquals("it does answer", "${eyes.size} things need your attention", headline(rest))
    }

    @Test fun startsWithWhatWasWatchedBefore() {
        val cached = Eyes.fromCache(Eyes.toCache(mapOf("a" to Report(emptyList(), Eyes.parse(body))))).getValue("a").eyes
        assertEquals(Eyes.parse(body).map { it.key to it.title }, cached.map { it.key to it.title })
        assertTrue(cached.all { it.level == Level.UNKNOWN && it.note == Eyes.CHECKING })
        assertTrue(Eyes.fromCache("nonsense").isEmpty())
        assertTrue(Eyes.fromCache(null).isEmpty())
    }

    @Test fun leavesNothingWithoutAName() = assertEquals(
        listOf("NAS", "10.0.0.2", "Machine"),
        listOf(named(" NAS ", "10.0.0.2", "Machine"), named(" ", "10.0.0.2", "Machine"), named("", "", "Machine")),
    )

    @Test fun saysItInWords() {
        fun service(l: Level, note: String = "") = Eye("service:$l$note", Eye.SERVICE, "s", "", l, note)
        val machine = Eye("pc:machine", Eye.MACHINE, "pc", "pc", Level.OK, "")
        val fine = listOf(service(Level.OK), service(Level.OK, "2"), machine)
        assertEquals("All is well" to "1 machine · all 2 services up", headline(fine) to subline(fine))
        val bad = fine + service(Level.CRIT)
        assertEquals("1 thing needs your attention" to "1 machine · 2 of 3 services up", headline(bad) to subline(bad))
        assertEquals("Worth a look", headline(fine + machine.copy(key = "d", kind = "disk", level = Level.WARN)))
        assertEquals("1 thing needs your attention", headline(fine + machine.copy(key = "b", kind = Eye.BACKUP, level = Level.WARN)))
        assertEquals("Looking around…", headline(bad + service(Level.UNKNOWN, Eyes.CHECKING)))
        assertEquals("Nothing answers", headline(listOf(service(Level.CRIT), service(Level.CRIT, "2"), machine.copy(level = Level.UNKNOWN))))
        assertEquals("1 machine · all 2 services up · 1 out of sight", subline(fine + service(Level.UNKNOWN, Eyes.HIDDEN)))
        assertEquals("1 machine · 1 out of sight", subline(listOf(machine, service(Level.UNKNOWN, Eyes.HIDDEN))))
        assertEquals(
            listOf("1 machine", "1 disk", "2 machines, disks"),
            listOf(listOf(machine), listOf(machine.copy(kind = "disk")), listOf(machine, machine)).map { tally(it, "machines, disks") },
        )
        assertEquals("Your VPN is off", headline(fine, Away.VPN_OFF))
    }
}
