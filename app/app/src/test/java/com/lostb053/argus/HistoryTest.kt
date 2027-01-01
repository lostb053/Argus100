package com.lostb053.argus

import com.lostb053.argus.data.History
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class HistoryTest {
    private val now = 10_000_000L
    private fun s(minAgo: Long, up: Boolean) = (now - minAgo) * 2 + if (up) 1 else 0

    @Test fun emptyHistoryHasNoNumbers() {
        val r = History.summarize(emptyList(), now)
        assertNull(r.day)
        assertNull(r.week)
        assertEquals(24, r.buckets.size)
        assertEquals(24, r.buckets.count { it == null })
    }

    @Test fun ratiosAndBuckets() {
        val samples = listOf(s(0, true), s(15, false), s(30, true), s(45, true), s(3 * 24 * 60, false))
        val r = History.summarize(samples, now)
        assertEquals(0.75f, r.day ?: 0f, 0.001f)
        assertEquals(0.6f, r.week ?: 0f, 0.001f)
        // The latest hour holds the four recent samples (three up, one down); the hour before has none.
        assertEquals(0.75f, r.buckets.last() ?: 0f, 0.001f)
        assertNull(r.buckets[22])
    }
}
