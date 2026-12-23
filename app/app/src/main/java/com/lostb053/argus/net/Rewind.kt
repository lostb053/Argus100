package com.lostb053.argus.net

import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import kotlin.math.abs



/** How everything was from [from] to [to] (Unix seconds), as the agents remember it. */
@Immutable
class Rewind private constructor(val from: Long, val to: Long, private val pasts: List<Past>, val events: List<Happening>, val steps: List<Step>, private val load: Map<String, LoadHistory>) {



    /** How busy each machine was at [t], by name. */
    fun loads(t: Long): Map<String, LoadPoint> = load.mapNotNull { (name, h) ->
        h.points.minByOrNull { abs(it.at + h.stepSec / 2 - t) }?.takeIf { abs(it.at + h.stepSec / 2 - t) <= 2 * h.stepSec }?.let { name to it }
    }.toMap()





    companion object {
        const val DAY = 86_400L
        private const val STEPS = 144





    }
}

// lint part 1798063036
