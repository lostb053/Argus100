package com.lostb053.argus.net.agent

import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONException
import org.json.JSONObject
import java.time.OffsetDateTime
import java.time.format.DateTimeParseException

/** Average CPU and memory, in percent, over the time step starting at [at] (Unix seconds). */
@androidx.compose.runtime.Immutable
data class LoadPoint(val at: Long, val cpu: Double, val memory: Double)

/** One host's CPU and memory over time, oldest first. Times without data are missing. */
@androidx.compose.runtime.Immutable
data class LoadHistory(val from: Long, val to: Long, val stepSec: Long, val points: List<LoadPoint>) {
    /** The points in unbroken stretches: a step or two without data starts a new one. */
    fun runs(): List<List<LoadPoint>> {
        val out = mutableListOf<MutableList<LoadPoint>>()
        points.forEach { p ->
            val last = out.lastOrNull()?.last()
            if (last == null || p.at - last.at > 2 * stepSec) out += mutableListOf(p) else out.last() += p
        }
        return out
    }

    companion object {
        private const val HOURS = 24

        /** Every host's last day by name, or null from an agent that is offline or too old to keep it. */
        fun fetch(base: String, token: String): Map<String, LoadHistory>? = Agent.attempt("reading the CPU and memory history") {
            StatusChecker.get("$base/v1/history?hours=$HOURS", Agent.auth(token))?.let(::parse)
        }

        /** Parses the body of GET /v1/history. */
        fun parse(body: String): Map<String, LoadHistory> = parse(JSONObject(body))

        fun parse(o: JSONObject): Map<String, LoadHistory> {
            val from = seconds(o.getString("from"))
            val to = seconds(o.getString("to"))
            if (to <= from) throw JSONException("the history ends before it starts")
            val hosts = o.getJSONArray("hosts")
            return (0 until hosts.length()).associate { i ->
                val h = hosts.getJSONObject(i)
                val points = h.getJSONArray("points")
                h.getString("name") to LoadHistory(
                    from,
                    to,
                    o.getLong("stepSec"),
                    (0 until points.length()).map { n ->
                        points.getJSONObject(n).let { LoadPoint(it.getLong("at"), it.getDouble("cpu"), it.getDouble("memory")) }
                    },
                )
            }
        }

        internal fun seconds(time: String): Long = try {
            OffsetDateTime.parse(time).toEpochSecond()
        } catch (e: DateTimeParseException) {
            throw JSONException("not a time: ${e.parsedString}")
        }
    }
}
