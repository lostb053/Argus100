package com.lostb053.argus

import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.ByItself
import com.lostb053.argus.net.agent.Controls
import com.lostb053.argus.net.agent.Keeper
import com.lostb053.argus.net.agent.LogName
import com.lostb053.argus.net.agent.OwnFix
import com.lostb053.argus.net.agent.ServiceAction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControlsTest {
    private val agent = sampleConfig().services.last()
    private val catalog = AgentServices.parse(
        """{"hosts":[{"id":"h","name":"Server","addresses":[{"address":"192.168.1.10"}]}],
        "services":[{"id":"s1","name":"Sonarr","type":"sonarr","host":"h","port":8989,"path":"/sonarr"}]}""",
    )

    @Test fun readsWhatCanBeDone() {
        val c = Controls.parse(
            """{"key":"service:s1","on":true,"kind":"docker","name":"sonarr","host":"Server","state":"running",
            "do":["restart","stop","dance"],"auto":true,"canAuto":true,"logs":[{"id":"own","name":"sonarr"},{"id":"0","name":"sonarr.txt"}],"actions":[]}""",
        )
        assertEquals(listOf(ServiceAction.RESTART, ServiceAction.STOP), c.offers)
        assertEquals(listOf(LogName("own", "sonarr"), LogName("0", "sonarr.txt")), c.logs)
        assertEquals("Container", c.kindText)
        assertTrue(c.running == true && c.byItself == ByItself.RESTART && c.canAuto && !c.gaveUp && c.fixes.isEmpty())
        assertEquals(listOf(ByItself.NOTHING, ByItself.RESTART), c.choices)
        assertTrue(c.wantsAsking(ServiceAction.STOP))
        assertFalse("it is only gone for a moment", c.wantsAsking(ServiceAction.RESTART))
        assertTrue("a program may have to be ended", c.copy(kind = "program").wantsAsking(ServiceAction.RESTART))
    }

    @Test fun readsTheFixesOfAService() {
        val c = Controls.parse(
            """{"key":"service:s1","on":true,"kind":"docker","host":"Server","state":"running","do":["restart"],
            "auto":false,"autoFix":"b","canAuto":true,"fixes":[{"id":"a","name":"Remove stale locks","can":true},{"id":"b","name":"Clear the cache","can":false}]}""",
        )
        val (locks, cache) = c.fixes
        assertEquals(OwnFix("a", "Remove stale locks", true), locks)
        assertEquals("fix:a", locks.word)
        assertEquals(ByItself("auto-fix:b", "Clear the cache"), c.byItself)
        assertEquals("one of them, never two", listOf(ByItself.NOTHING, ByItself.RESTART, ByItself.run(locks), ByItself.run(cache)), c.choices)
        val stuck = Controls.parse("""{"key":"service:s1","on":true,"autoFix":"gone","fixes":[{"id":"a","name":"Remove stale locks","can":false}]}""")
        assertEquals("the agent doesn't know how to start it", listOf(ByItself.NOTHING, ByItself.run(stuck.fixes.single())), stuck.choices)
        assertEquals(ByItself.NOTHING, stuck.byItself)
    }

    @Test fun knowsLittleAboutWhatIsNotSetUp() {
        val c = Controls.parse("""{"key":"service:s1","on":false,"do":null,"logs":null}""")
        assertNull(c.running)
        assertTrue(c.offers.isEmpty() && c.logs.isEmpty() && c.kindText.isEmpty())
    }

    @Test fun findsTheAgentBehindAService() {
        val cfg = sampleConfig()
        val catalogs = mapOf(AGENT to catalog)
        val here = Keeper(agent, "http://pc:7780", "s1")
        fun behind(id: String, url: String? = here.base) = Controls.behind(cfg, catalogs, id) { url }
        assertEquals("one that only the agent has", here.copy(id = "n1"), behind("$AGENT:n1"))
        assertEquals("one that this phone has, too", here, behind(cfg.services.first().id))
        assertNull("out of reach", behind("$AGENT:n1", null))
        assertNull("not one of the agent's", behind(AGENT))
    }

    @Test fun asksNothingWithoutThePairingCode() {
        val k = Keeper(agent.copy(pairing = ""), "http://127.0.0.1:1", "s1")
        listOf(Controls.ask(k, ServiceAction.STOP), Controls.auto(k, ByItself.RESTART), Controls.run(k, OwnFix("a", "Clear", true)), Controls.log(k, "own")).forEach {
            assertTrue(it.text, !it.well && "Scan a new code" in it.text)
        }
    }

    private companion object {
        const val AGENT = "agent"
    }
}
