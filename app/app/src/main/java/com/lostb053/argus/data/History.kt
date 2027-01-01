package com.lostb053.argus.data

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

/**
 * Up/down samples per service for the last 7 days, kept in a small JSON file.
 * Each sample is (epoch minute * 2 + up), so one Long holds both time and state.
 */
object History {
    private const val KEEP_MIN = 7 * 24 * 60L
    private const val MIN_GAP_MIN = 5L
    private var cache: MutableMap<String, MutableList<Long>>? = null

    private fun file(ctx: Context) = File(ctx.filesDir, "uptime.json")

    @Synchronized
    private fun load(ctx: Context): MutableMap<String, MutableList<Long>> {
        cache?.let { return it }
        val m = mutableMapOf<String, MutableList<Long>>()
        try {
            val f = file(ctx)
            if (f.exists()) {
                val o = JSONObject(f.readText())
                o.keys().forEach { k ->
                    val a = o.getJSONArray(k)
                    m[k] = MutableList(a.length()) { a.getLong(it) }
                }
            }
        } catch (_: Exception) {}
        cache = m
        return m
    }

    @Synchronized
    fun erase(ctx: Context) {
        cache = null
        file(ctx).delete()
    }

    /** Record one round of checks. Samples closer than 5 minutes to the previous one are skipped. */
    @Synchronized
    fun record(ctx: Context, states: Map<String, Boolean>) {
        if (states.isEmpty()) return
        val m = load(ctx)
        val now = System.currentTimeMillis() / 60_000
        var changed = false
        states.forEach { (id, up) ->
            val list = m.getOrPut(id) { mutableListOf() }
            val last = list.lastOrNull()?.let { it / 2 }
            if (last == null || now - last >= MIN_GAP_MIN) {
                list += now * 2 + if (up) 1 else 0
                changed = true
            }
            list.removeAll { it / 2 < now - KEEP_MIN }
        }
        if (!changed) return
        try {
            val o = JSONObject()
            m.forEach { (k, v) -> o.put(k, JSONArray(v)) }
            val tmp = File(ctx.filesDir, "uptime.json.tmp")
            tmp.writeText(o.toString())
            tmp.renameTo(file(ctx))
        } catch (_: Exception) {}
    }

    @androidx.compose.runtime.Immutable
    data class Summary(val day: Float?, val week: Float?, val buckets: List<Float?>)

    /** Uptime over 24h and 7d, plus [n] buckets covering the last 24h (fraction up, or null for no data). */
    @Synchronized
    fun summary(ctx: Context, id: String, n: Int = 24): Summary = summarize(load(ctx)[id].orEmpty(), System.currentTimeMillis() / 60_000, n)

    /** Pure part of [summary], for tests. [samples] are encoded as (epoch minute * 2 + up). */
    fun summarize(samples: List<Long>, nowMin: Long, n: Int = 24): Summary {
        fun ratio(s: List<Long>): Float? = if (s.isEmpty()) null else s.count { it % 2 == 1L }.toFloat() / s.size
        val span = 24 * 60L / n
        val buckets = (0 until n).map { i ->
            val start = nowMin - 24 * 60 + i * span
            ratio(
                samples.filter {
                    val t = it / 2
                    t > start && t <= start + span
                },
            )
        }
        return Summary(
            ratio(samples.filter { it / 2 >= nowMin - 24 * 60 }),
            ratio(samples.filter { it / 2 >= nowMin - KEEP_MIN }),
            buckets,
        )
    }

    @Synchronized
    fun all(ctx: Context, ids: Collection<String>): Map<String, Summary> = ids.associateWith { summary(ctx, it) }
}
