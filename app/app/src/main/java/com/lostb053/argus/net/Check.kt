package com.lostb053.argus.net

import org.json.JSONObject
import java.time.Instant
import java.time.OffsetDateTime

/** What goes wrong without a sound, so the agent looks after it: a login that has to ask, or a backup that has to come. */
@androidx.compose.runtime.Immutable
data class Check(
    /** The same as of its [Eye]. */
    val key: String,
    /** [Eye.LOGIN] or [Eye.BACKUP]. */
    val kind: String,
    val name: String,
    val level: Level,
    /** How it is, in a few words. */
    val note: String,
    val checkedAt: Instant?,
    /** The address that has to ask for a login, and the host that did when this was set up. */
    val url: String,
    val by: String,
    /** The machine and folder that a new backup comes to at least every so many [hours]. */
    val host: String,
    val path: String,
    val hours: Int,
    /** The name of the newest file there, and when it is from. */
    val newest: String,
    val newestAt: Instant?,
) {
    /** How much of the time until the next backup is due is over at [now], from 0 to 1. */
    fun over(now: Instant): Float =
        if (newestAt == null || hours <= 0) 1f else ((now.epochSecond - newestAt.epochSecond) / (hours * 3600f)).coerceIn(0f, 1f)

    companion object {
        /** The checks in the body of GET /v1/status. None from an agent before 1.2. */
        fun parse(body: String): List<Check> {
            val list = JSONObject(body).optJSONArray("checks") ?: return emptyList()
            return (0 until list.length()).mapNotNull { list.optJSONObject(it) }.map(::check)
        }

        private fun check(o: JSONObject): Check {
            val newest = o.optJSONObject("newest")
            return Check(
                key = "check:" + o.optString("id"), kind = o.optString("kind"), name = o.optString("name"),
                level = Level.from(o.optString("level")), note = o.optString("note"), checkedAt = time(o.optString("checkedAt")),
                url = o.optString("url"), by = o.optString("by"),
                host = o.optString("host"), path = o.optString("path"), hours = o.optInt("hours"),
                newest = newest?.optString("name").orEmpty(), newestAt = time(newest?.optString("modified").orEmpty()),
            )
        }

        private fun time(s: String): Instant? = try {
            OffsetDateTime.parse(s).toInstant()
        } catch (_: java.time.format.DateTimeParseException) {
            null // it isn't always there
        }
    }
}
