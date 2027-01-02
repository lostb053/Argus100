package com.lostb053.argus

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.ui.settings.Page
import com.lostb053.argus.ui.settings.Pages
import com.lostb053.argus.ui.settings.Topic
import com.lostb053.argus.ui.settings.networkLine
import com.lostb053.argus.ui.settings.servicesByMachine
import com.lostb053.argus.ui.settings.servicesLine
import org.junit.Assert.assertEquals
import org.junit.Test

class SettingsPagesTest {
    private fun service(id: String, host: String, type: ServiceType = ServiceType.GENERIC) = Service(id, id, type, host, port = 80)

    private val cfg = Config(
        listOf(Host("h1", "Attic", emptyList()), Host("h2", "Cellar", emptyList())),
        listOf(service("a", "h1", ServiceType.AGENT), service("a:x", "h2"), service("a:y", "h1"), service("lost", "gone")),
        emptyList(),
    )

    private fun from(id: String) = if (id.startsWith("a:")) "Argus Agent" else null

    @Test
    fun theWayBackGoesThroughThePagesThatWereOpened() {
        val machines = Pages.open("", Page(Topic.MACHINES))
        val machine = Pages.open(machines, Page(Topic.MACHINE, "a:host 1"))
        assertEquals(listOf(Page(Topic.MACHINES), Page(Topic.MACHINE, "a:host 1")), Pages.of(machine))
        assertEquals(machines, Pages.back(machine))
        assertEquals("", Pages.back(machines))
        assertEquals(emptyList<Page>(), Pages.of(""))
    }

    @Test
    fun aPageOfAnotherVersionIsLeftOut() = assertEquals(listOf(Page(Topic.ABOUT)), Pages.of("NO_LONGER_THERE x\nABOUT"))

    @Test
    fun servicesStandUnderTheirMachineAndNoneIsLeftOut() = assertEquals(
        listOf("Attic" to listOf("a:y"), "Cellar" to listOf("a:x"), "Without a machine" to listOf("lost")),
        servicesByMachine(cfg).map { (name, s) -> name to s.map { it.id } },
    )

    @Test
    fun theLineOfTheServicesSaysWhereTheyComeFrom() {
        assertEquals("3, 2 of them from Argus Agent", servicesLine(cfg, ::from))
        assertEquals("2, all from Argus Agent", servicesLine(cfg.copy(services = cfg.services.filter { it.id != "lost" }), ::from))
        assertEquals("3", servicesLine(cfg) { null })
        assertEquals("None yet", servicesLine(cfg.copy(services = cfg.services.take(1)), ::from))
    }

    @Test
    fun theLineOfTheNetworksSaysWhatIsMissing() = assertEquals("No tunnel set, no network is yours yet", networkLine("", emptySet()))
}
