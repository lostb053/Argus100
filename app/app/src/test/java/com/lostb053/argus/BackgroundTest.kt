package com.lostb053.argus

import com.lostb053.argus.alerts.backgroundMinutes
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.ServiceType
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class BackgroundTest {
    private val all = sampleConfig()
    private val onlyAgent = all.copy(services = all.services.filter { it.type == ServiceType.AGENT })

    @Test fun nothingRunsWithOnlyAnAgent() {
        assertNull(backgroundMinutes(onlyAgent, alerts = false, updateCheck = false))
        assertNull(backgroundMinutes(Config.empty(), alerts = true, updateCheck = false))
    }

    @Test fun runsForWhatIsSwitchedOn() {
        assertEquals(15L, backgroundMinutes(onlyAgent, alerts = true, updateCheck = false))
        assertEquals(720L, backgroundMinutes(onlyAgent, alerts = false, updateCheck = true))
        // The phone keeps the uptime history of its own services.
        assertEquals(15L, backgroundMinutes(all, alerts = false, updateCheck = false))
    }
}
