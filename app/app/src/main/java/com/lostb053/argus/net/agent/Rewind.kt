package com.lostb053.argus.net.agent

import androidx.compose.runtime.Immutable
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import kotlin.math.abs

/** Something that happened at [at] (Unix seconds). [kind] is restart, update, worse, better, fix, unfixed, asleep or awake. */
@Immutable
data class Happening(val at: Long, val key: String, val kind: String, val level: Level, val title: String, private val text: String) {
    /** What it was, in words that go after the title. */
    val says: String get() = if (kind == BETTER && text.firstOrNull()?.isDigit() == false) "$text again" else text

    companion object {
        const val WORSE = "worse"
        const val BETTER = "better"

        /** Argus started it again, or could not. */
        const val FIXED = "fix"
        const val UNFIXED = "unfixed"
    }
}

/** One of 144 equal parts of the time: the worst there was, and how busy the busiest machine was, in percent. */
@Immutable
data class Step(val level: Level, val load: Double?)

/** How everything was from [from] to [to] (Unix seconds), as the agents remember it. */
@Immutable
class Rewind private constructor(
    val from: Long,
    val to: Long,
    private val pasts: List<Past>,
    val events: List<Happening>,
    val steps: List<Step>,
    private val load: Map<String, LoadHistory>,
) {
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
    fun lastDay(): Map<String, LoadHistory>? = if (load.isEmpty() || to - from > DAY + 60) null else load

    fun share(t: Long): Float = ((t - from).toFloat() / (to - from)).coerceIn(0f, 1f)

    /** What happened, in groups no further apart than anyone could tell. */
    val moments: List<List<Happening>> = events.fold(mutableListOf<MutableList<Happening>>()) { all, e ->
        if (all.isNotEmpty() && e.at - all.last()[0].at < (to - from) / STEPS) all.last() += e else all += mutableListOf(e)
        all
    }

    /** The so many events around [t], the latest one before it among them. */
    fun around(t: Long, count: Int): List<Happening> {
        val before = events.indexOfLast { it.at <= t }
        return events.drop((before - 1).coerceIn(0, maxOf(0, events.size - count))).take(count)
    }

    companion object {
        const val DAY = 86_400L
        private const val STEPS = 144

        /**
         * What the agent at [base] remembers of the last [hours], or null from one that is offline or too old.
         * [idOf] names its services as this phone does.
         */
        fun fetch(base: String, token: String, hours: Int, idOf: (String) -> String): Rewind? =
            Agent.attempt("reading how it was") { StatusChecker.get("$base/v1/rewind?hours=$hours", Agent.auth(token))?.let { parse(it, idOf) } }

        /** Parses the body of GET /v1/rewind. */
        fun parse(body: String, idOf: (String) -> String = { it }): Rewind {
            val o = JSONObject(body)
            val from = LoadHistory.seconds(o.getString("from"))
            val to = LoadHistory.seconds(o.getString("to"))
            if (to <= from) throw JSONException("the time ends before it starts")
            fun key(k: String) = Eyes.keyHere(k, idOf)
            fun title(e: JSONObject) = Eye("", "", e.optString("name"), e.optString("host"), Level.UNKNOWN, "").title
            val steps = o.getJSONArray("steps").map { s -> Step(level(s), s.optDouble("load").takeUnless { it.isNaN() }) }
            if (steps.isEmpty()) throw JSONException("the time has no steps")
            val blind = o.getJSONArray("blind").map { it.getLong("from") until it.getLong("to") }
            return Rewind(
                from,
                to,
                o.getJSONArray("eyes").map { e ->
                    val eye = Eye(key(e.getString("key")), e.optString("kind"), e.optString("name"), e.optString("host"), Level.UNKNOWN, "")
                    Past(eye, e.getJSONArray("was").map { Was(it.getLong(AT), if (it.optBoolean("gone")) null else level(it), it.optString("note")) }, blind)
                },
                o.getJSONArray("events").map {
                    Happening(it.getLong(AT), key(it.optString("key")), it.optString("kind"), level(it), title(it), it.optString("text"))
                },
                steps,
                o.optJSONObject("history")?.let(LoadHistory::parse).orEmpty(),
            )
        }

        /** What several agents remember, as one. A machine that two of them watch counts once. */
        fun merge(all: Collection<Rewind>): Rewind? {
            val first = all.firstOrNull() ?: return null
            if (all.size == 1) return first
            return Rewind(
                all.minOf { it.from },
                all.maxOf { it.to },
                all.flatMap { it.pasts }.distinctBy { it.eye.key },
                all.flatMap { it.events }.distinctBy { Triple(it.key, it.kind, it.at / 60) }.sortedBy { it.at },
                first.steps.indices.map { i ->
                    all.mapNotNull { it.steps.getOrNull(i) }.reduce { a, b -> Step(worse(a.level, b.level), listOfNotNull(a.load, b.load).maxOrNull()) }
                },
                all.fold(emptyMap()) { sum, r -> r.load + sum },
            )
        }

        private fun worse(a: Level, b: Level): Level = listOf(a, b).filter { it.bad }.maxOrNull() ?: if (a == Level.OK) a else b

        private const val AT = "at"

        private fun level(o: JSONObject): Level = Level.from(o.optString("level"))

        private fun <T> JSONArray.map(read: (JSONObject) -> T): List<T> = (0 until length()).map { read(getJSONObject(it)) }
    }
}
