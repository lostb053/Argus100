package com.lostb053.argus

import com.lostb053.argus.ui.common.Guard
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GuardTest {
    private var time = 1_000L
    private fun guard(wanted: Boolean) = Guard(wanted) { time }

    @Test fun opensOnceShown() {
        val g = guard(true)
        assertFalse(g.open)
        g.shown()
        assertTrue(g.open && g.fresh)
        time += Guard.FRESH_MILLIS
        assertTrue(g.open)
        assertFalse(g.fresh)
    }

    @Test fun closesAfterAWhileAway() {
        val g = guard(true)
        g.back() // the first start
        g.shown()
        g.enterShell()
        g.left()
        time += Guard.AWAY_MILLIS - 1
        g.back()
        assertTrue(g.open && g.shell)
        g.left()
        time += Guard.AWAY_MILLIS
        g.back()
        assertEquals(listOf(false, false, false), listOf(g.open, g.shell, g.fresh))
    }

    @Test fun terminalsCloseEvenWithoutALockOnTheApp() {
        val g = guard(false)
        assertTrue(g.open)
        g.enterShell()
        g.left()
        time += Guard.AWAY_MILLIS
        g.back()
        assertTrue(g.open)
        assertFalse(g.shell)
    }
}
