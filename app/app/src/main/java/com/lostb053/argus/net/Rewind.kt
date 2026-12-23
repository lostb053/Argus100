package com.lostb053.argus.net

import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import kotlin.math.abs

/** Something that happened at [at] (Unix seconds). [kind] is restart, update, worse, better, asleep or awake. */
@Immutable
data class Happening(val at: Long, val key: String, val kind: String, val level: Level, val title: String, private val text: String) {
    /** What it was, in words that go after the title. */
    val says: String get() = if (kind == BETTER && text.firstOrNull()?.isDigit() == false) "$text again" else text

    companion object {
        const val WORSE = "worse"
        const val BETTER = "better"
    }
}

/** One of 144 equal parts of the time: the worst there was, and how busy the busiest machine was, in percent. */
@Immutable
data class Step(val level: Level, val load: Double?)

/** How everything was from [from] to [to] (Unix seconds), as the agents remember it. */
@Immutable
class Rewind private constructor(val from: Long, val to: Long, private val pasts: List<Past>, val events: List<Happening>, val steps: List<Step>, private val load: Map<String, LoadHistory>) {
    /** How it was from [at] until the next one. Without a [level] it was not watched. */
    private data class Was(val at: Long, val level: Level?, val note: String)

    /** One eye over time, and when nobody looked. */
    private class Past(val eye: Eye, val was: List<Was>, val blind: List<LongRange>) {
        fun at(t: Long): Eye {
            val then = was.lastOrNull { it.at <= t }
            return when {
                then?.level == null -> eye.copy(level = Level.NONE, note = "not watched yet")
                blind.any { t in it } -> eye.copy(level = Level.UNKNOWN, note = "nobody was looking")
                else -> eye.copy(level = then.level, note = then.note)
            }
        }
    }

    /** Everything at [t], in the order of [live]. What isn't watched any more comes last. */
    fun at(t: Long, live: List<Eye>): List<Eye> {
        val then = pasts.associate { it.eye.key to it.at(t) }
        return live.map { e -> then[e.key]?.let { e.copy(level = it.level, note = it.note) } ?: e.copy(level = Level.UNKNOWN, note = "nobody remembers") } +
            then.values.filter { e -> live.none { it.key == e.key } }
    }

    /** Whether anyone was looking at [t]. */
    fun knows(t: Long): Boolean = pasts.any { p -> p.blind.none { t in it } }

    /** How busy each machine was at [t], by name. */
    fun loads(t: Long): Map<String, LoadPoint> = load.mapNotNull { (name, h) ->
        h.points.minByOrNull { abs(it.at + h.stepSec / 2 - t) }?.takeIf { abs(it.at + h.stepSec / 2 - t) <= 2 * h.stepSec }?.let { name to it }
    }.toMap()

    /** The last day's CPU and memory by machine, if that is what this is about. */
    val lastDay: Map<String, LoadHistory>? get() = load.takeIf { it.isNotEmpty() && to - from <= DAY + 60 }




    companion object {
        const val DAY = 86_400L
        private const val STEPS = 144





    }
}

// lint part 1798062777
