package com.lostb053.argus

import com.lostb053.argus.ui.Plumage
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The agent's window has the same tests (PlumageTests). */
class PlumageTest {
    @Test fun thereAreAHundredEyesAndMoreIfNeeded() {
        assertEquals(100, Plumage.places(0).size)
        assertEquals(100, Plumage.places(100).size)
        assertEquals(136, Plumage.places(101).size)
        assertEquals(136, Plumage.places(136).size)
        assertTrue(Plumage.places(500).size >= 500)
    }

    @Test fun theFirstFeathersFillWholeRingsFromTheMiddle() {
        val places = Plumage.places(0)
        val taken = Plumage.taken(places, 12)
        assertEquals(12, taken.size)
        assertEquals("the innermost ring is full", 9, taken.count { it.radius == places.first().radius })
        val outer = taken.filter { it.radius != places.first().radius }
        assertTrue("the rest is in the middle", outer.all { kotlin.math.abs(it.angle) < 25 })
        assertEquals("from left to right", taken.map { it.angle }.sorted(), taken.map { it.angle })
    }

    @Test fun noTwoFeathersCoverEachOther() {
        val at = Plumage.places(136).map { it.at() }
        val nearest = at.indices.minOf { i -> at.indices.filter { it != i }.minOf { j -> (at[i] - at[j]).getDistance() } }
        assertTrue("$nearest", nearest > 20)
    }
}
