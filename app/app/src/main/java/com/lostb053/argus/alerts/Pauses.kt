package com.lostb053.argus.alerts

import com.lostb053.argus.data.Service

/** What this phone is silent about for a while, because somebody works on it. An agent has pauses of its own. */
internal object Pauses {
    private const val HOST = "host:"

    /** How long one can last, in hours. */
    val hours = listOf(1, 4, 8, 24)

    fun keyOfHost(id: String): String = HOST + id

    /** When it is over, in epoch milliseconds, or null when it isn't paused. */
    fun until(pauses: Map<String, Long>, service: Service, now: Long): Long? =
        listOfNotNull(pauses[service.id], pauses[keyOfHost(service.hostId)]).maxOrNull()?.takeIf { it > now }

    fun covers(pauses: Map<String, Long>, service: Service, now: Long): Boolean = until(pauses, service, now) != null

    /** With one for [key] until then, or without when [until] is null. What is over goes. */
    fun with(pauses: Map<String, Long>, key: String, until: Long?, now: Long): Map<String, Long> =
        (pauses - key).filterValues { it > now } + listOfNotNull(until?.let { key to it })
}
