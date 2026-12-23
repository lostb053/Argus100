package com.lostb053.argus.net

import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import kotlin.math.abs



/** How everything was from [from] to [to] (Unix seconds), as the agents remember it. */
@Immutable
class Rewind private constructor(val from: Long, val to: Long, private val pasts: List<Past>, val events: List<Happening>, val steps: List<Step>, private val load: Map<String, LoadHistory>) {




    /** The last day's CPU and memory by machine, if that is what this is about. */
    val lastDay: Map<String, LoadHistory>? get() = load.takeIf { it.isNotEmpty() && to - from <= DAY + 60 }




    companion object {
        const val DAY = 86_400L
        private const val STEPS = 144





    }
}

// lint part 1798063081
