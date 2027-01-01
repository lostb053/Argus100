package com.lostb053.argus

import com.lostb053.argus.alerts.FixWorker
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.CustomFix
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Eyes
import com.lostb053.argus.net.agent.Fix
import com.lostb053.argus.net.agent.FixKind
import com.lostb053.argus.net.agent.Fixes
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.net.agent.Report
import com.lostb053.argus.ui.common.Beat
import com.lostb053.argus.ui.overview.Effort
import com.lostb053.argus.ui.overview.FixState
import com.lostb053.argus.ui.services.runnables
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Base64

class FixesTest {
    // Trimmed from what argus-agent sends.
    private val status = """{"eyes":[
        {"key":"service:s1","kind":"service","name":"Sonarr","host":"Server","level":"crit","note":"down: refused"},
        {"key":"service:n1","kind":"service","name":"Navidrome","host":"Server","level":"crit","note":"down: refused"},
        {"key":"server:unit:web","kind":"container","name":"web","host":"server","level":"crit","note":"not running"},
        {"key":"server:disk:/","kind":"disk","name":"/","host":"server","level":"crit","note":"93% full"}],
      "problems":[
        {"key":"service:s1","host":"Server","level":"crit","text":"Sonarr is down","fix":"start"},
        {"key":"service:n1","host":"Server","level":"crit","text":"Navidrome is down","fix":"busy"},
        {"key":"server:unit:web","host":"server","level":"crit","text":"server web is not running","fix":"restart"},
        {"key":"server:disk:/","host":"server","level":"crit","text":"server / 93% full"},
        {"key":"server:unit:db","host":"server","level":"crit","text":"server db is odd","fix":"dance"}]}"""
    private val report = Report(emptyList(), Eyes.parse(status), problems = requireNotNull(Agent.reported(status)))

    // The agent watches the Sonarr that this phone has set up itself, too.
    private val catalog = AgentServices.parse(
        """{"hosts":[{"id":"h","name":"Server","addresses":[{"address":"192.168.1.10"}]}],
        "services":[{"id":"s1","name":"Sonarr","type":"sonarr","host":"h","port":8989,"path":"/sonarr"},{"id":"n1","name":"Navidrome","type":"navidrome","host":"h","port":4533}]}""",
    )

    @Test fun findsWhatCanBeStartedAgain() {
        val fixes = Fixes.all(sampleConfig(), mapOf(AGENT to catalog), mapOf(AGENT to report))
        val mine = Eyes.keyOf(sampleConfig().services.first())
        assertEquals(mapOf(mine to FixKind.START, "service:agent:n1" to FixKind.BUSY, "server:unit:web" to FixKind.RESTART), fixes.mapValues { it.value.kind })
        assertEquals(Fix(AGENT, THEIR_SONARR, SONARR, FixKind.START), fixes[mine])
        assertTrue("an agent before 1.2", Fixes.all(sampleConfig(), emptyMap(), mapOf(AGENT to Report(emptyList(), emptyList()))).isEmpty())
    }

    // The agent has the same numbers in its own test (fixes_test.go).
    @Test fun provesThatItWasPaired() {
        val secret = Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(32) { it.toByte() })
        assertEquals("0ARYmhpevbJwmy2I+ZXqr8Z10Dx6/PwJ0Mmtu5Hx/ro=", Base64.getEncoder().encodeToString(Fixes.proof(secret, "CHALLENGE", "service:shop")))
        assertEquals(
            "7oMUX8HUDVyQbM8ri3XBoT4lKHLrdtFnrVUzcnaML64=",
            Base64.getEncoder().encodeToString(Fixes.proof(secret, "CHALLENGE", "service:shop\u0000restart")),
        )
    }

    @Test fun needsThePairingCode() {
        val agent = sampleConfig().services.last().copy(pairing = "")
        val outcome = Fixes.ask("http://127.0.0.1:1", agent, THEIR_SONARR)
        assertTrue(outcome.text, !outcome.well && "Scan a new code" in outcome.text)
    }

    private fun key(name: String) = "service:$name"
    private fun eye(name: String, level: Level = Level.CRIT) = Eye(key(name), Eye.SERVICE, name, "", level, "")
    private fun fix(name: String, kind: FixKind = FixKind.START) = Fix(AGENT, key(name), name, kind)

    @Test fun saysHowItGoes() {
        val (down, busy, asked) = listOf(fix("down"), fix("busy", FixKind.BUSY), fix("asked"))
        val (failed, well) = fix("failed") to key("well")
        val efforts =
            mapOf(asked.key to Effort(Level.CRIT), failed.key to Effort(Level.CRIT, Outcome(false, "No")), well to Effort(Level.CRIT, Outcome(true, "Yes")))
        val fixing = FixState(listOf(down, busy, asked, failed).associateBy { it.key }, efforts)
        assertEquals(
            listOf(Beat.NONE, Beat.WAKING, Beat.WAKING, Beat.NONE, Beat.WELL),
            listOf(down.key, busy.key, asked.key, failed.key, well).map(fixing::beat),
        )
        assertNull(fixing.beat(key("other")))
        assertEquals(asked.key, fixing.waking())
        assertNull(FixState().waking())
    }

    @Test fun listsTroubleAndWhatWasJustStarted() {
        val disk = Eye("pc:disk:C:", "disk", "C:", "pc", Level.WARN, "85% full")
        val (one, two, three) = listOf(eye("one"), eye("two", Level.OK), eye("three"))
        val eyes = listOf(one, two, three, eye("four", Level.OK), disk)
        assertEquals(listOf(one, three), FixState().troubles(eyes))
        // It stays where it was for as long as it is said how that went.
        val well = FixState(efforts = mapOf(two.key to Effort(Level.CRIT, Outcome(true, "two answers again"))))
        assertEquals(listOf(one, two, three), well.troubles(eyes))
        assertEquals("worth a look when there is nothing worse", listOf(disk), FixState().troubles(eyes.filter { !it.trouble }))
    }

    @Test fun namesTheButtonsOfAnAlert() {
        val (start, restart) = fix(SONARR) to fix("web", FixKind.RESTART)
        assertEquals(listOf("Restart" to start), FixWorker.labels(listOf(start)))
        assertEquals(listOf("Restart" to restart), FixWorker.labels(listOf(restart)))
        assertEquals(listOf("Restart Sonarr" to start, "Restart web" to restart), FixWorker.labels(listOf(start, restart)))
    }

    @Test fun listsWhatSomebodyWrote() {
        val body = """{"custom":[{"key":"custom:a","name":"Clear the cache","host":"server"},{"key":"custom:b","name":"Fetch","host":"pc","busy":true},{"key":"custom:c","name":"Sync","host":"pc"}]}"""
        val fixes = CustomFix.parse(body)
        assertEquals(CustomFix("custom:a", "Clear the cache", "server", false), fixes.first())
        assertTrue("an agent before 1.6", CustomFix.parse("{}").isEmpty())

        val reports = mapOf(AGENT to Report(emptyList(), emptyList(), custom = fixes))
        assertEquals(listOf("server", "Running…", "pc"), runnables(reports, emptyMap()).map { it.line })
        // What was asked for here is running, whatever the agent said before.
        val runs = mapOf("agent/custom:a" to null, "agent/custom:c" to Outcome(false, "Sync didn't work."), "other/custom:b" to null)
        val now = runnables(reports, runs)
        assertEquals(listOf(true, true, false), now.map { it.running })
        assertEquals("Sync didn't work.", now.last().line)
    }

    private companion object {
        const val AGENT = "agent"
        const val SONARR = "Sonarr"
        const val THEIR_SONARR = "service:s1"
    }
}
