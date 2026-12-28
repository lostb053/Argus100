package com.lostb053.argus

import com.lostb053.argus.net.AgentServices
import com.lostb053.argus.net.ByItself
import com.lostb053.argus.net.Controls
import com.lostb053.argus.net.Deed
import com.lostb053.argus.net.Keeper
import com.lostb053.argus.net.LogName
import com.lostb053.argus.net.OwnFix
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControlsTest {
    private val agent = sampleConfig().services.last()
    private val catalog = AgentServices.parse("""{"hosts":[{"id":"h","name":"Server","addresses":[{"address":"192.168.1.10"}]}],
        "services":[{"id":"s1","name":"Sonarr","type":"sonarr","host":"h","port":8989,"path":"/sonarr"}]}""")

    @Test fun readsWhatCanBeDone() {
        val c = Controls.parse("""{"key":"service:s1","on":true,"kind":"docker","name":"sonarr","host":"Server","state":"running",
            "do":["restart","stop","dance"],"auto":true,"canAuto":true,"logs":[{"id":"own","name":"sonarr"},{"id":"0","name":"sonarr.txt"}],"actions":[]}""")
        assertEquals(listOf(Deed.RESTART, Deed.STOP), c.deeds)
        assertEquals(listOf(LogName("own", "sonarr"), LogName("0", "sonarr.txt")), c.logs)
        assertEquals("Container", c.kindText)
        assertTrue(c.running == true && c.byItself == ByItself.RESTART && c.canAuto && !c.gaveUp && c.fix == null)
        assertEquals(listOf(ByItself.NOTHING, ByItself.RESTART), c.choices)
        assertTrue(c.wantsAsking(Deed.STOP))
        assertFalse("it is only gone for a moment", c.wantsAsking(Deed.RESTART))
        assertTrue("a program may have to be ended", c.copy(kind = "program").wantsAsking(Deed.RESTART))
    }

    @Test fun readsTheFixOfAService() {
        val c = Controls.parse("""{"key":"service:s1","on":true,"kind":"docker","host":"Server","state":"running","do":["restart"],
            "auto":false,"autoFix":true,"canAuto":true,"fix":{"name":"Remove stale locks","can":true}}""")
        assertEquals(OwnFix("Remove stale locks", true), c.fix)
        assertEquals(listOf(Deed.RESTART, Deed.FIX), c.deeds)
        assertEquals(ByItself.FIX, c.byItself)
        assertEquals("one of three, never two", ByItself.entries, c.choices)
        assertTrue("a script can do anything", c.wantsAsking(Deed.FIX))
        val stuck = Controls.parse("""{"key":"service:s1","on":true,"fix":{"name":"Remove stale locks","can":false}}""")
        assertTrue(stuck.deeds.isEmpty())
        assertEquals("the agent doesn't know how to start it", listOf(ByItself.NOTHING, ByItself.FIX), stuck.choices)
    }

    @Test fun knowsLittleAboutWhatIsNotSetUp() {
        val c = Controls.parse("""{"key":"service:s1","on":false,"do":null,"logs":null}""")
        assertNull(c.running)
        assertTrue(c.deeds.isEmpty() && c.logs.isEmpty() && c.kindText.isEmpty())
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
        listOf(Controls.ask(k, Deed.STOP), Controls.auto(k, ByItself.FIX), Controls.log(k, "own")).forEach { assertTrue(it.text, !it.well && "Scan the code" in it.text) }
    }

    private companion object {
        const val AGENT = "agent"
    }
}
