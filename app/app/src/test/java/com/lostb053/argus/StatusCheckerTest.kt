package com.lostb053.argus

import com.lostb053.argus.net.StatusChecker
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.LocalTime

class StatusCheckerTest {
    @Test fun saysUntilWhenAdGuardIsPaused() {
        val now = LocalTime.of(23, 55, 30)
        assertEquals("on", StatusChecker.protection(true, 0, now))
        assertEquals("OFF", StatusChecker.protection(false, 0, now))
        assertEquals("paused until 00:05", StatusChecker.protection(false, 590_000, now))
    }
}
