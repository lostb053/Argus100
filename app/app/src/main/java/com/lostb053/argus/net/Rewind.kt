package com.lostb053.argus.net

import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import kotlin.math.abs



/** How everything was from [from] to [to] (Unix seconds), as the agents remember it. */
@Immutable
class Rewind private constructor(val from: Long, val to: Long, private val pasts: List<Past>, val events: List<Happening>, val steps: List<Step>, private val load: Map<String, LoadHistory>) {

    /** Everything at [t], in the order of [live]. What isn't watched any more comes last. */
    fun at(t: Long, live: List<Eye>): List<Eye> {
        val then = pasts.associate { it.eye.key to it.at(t) }
        return live.map { e -> then[e.key]?.let { e.copy(level = it.level, note = it.note) } ?: e.copy(level = Level.UNKNOWN, note = "nobody remembers") } +
            then.values.filter { e -> live.none { it.key == e.key } }
    }

    /** Whether anyone was looking at [t]. */
    fun knows(t: Long): Boolean = pasts.any { p -> p.blind.none { t in it } }






    companion object {
        const val DAY = 86_400L
        private const val STEPS = 144





    }
}

// lint part 1798063002
