package com.lostb053.argus.data

/*
 * The order machines, services, terminals and the parts of the dashboard are shown in. It is kept apart from the lists themselves, because what
 * an agent brings is not in them. Anything the user has not arranged yet comes last, in its own order.
 */

val Host.orderKey: String get() = "h:$id"
val Service.orderKey: String get() = "s:$id"
val SshTarget.orderKey: String get() = "t:$id"

/** The parts of the dashboard, in the order they come in at first. What is wrong always stands above them. */
enum class Part(val title: String) {
    NOW("Now"),
    SERVICES("Services"),
    TERMINALS("Terminals"),
    MACHINES("Machines"),
    CHECKS("Checks"),
    FIXES("Custom fixes"),
    ;

    val orderKey: String get() = "p:${name.lowercase()}"
}

fun Config.parts(): List<Part> = Part.entries.sortedBy { p -> order.indexOf(p.orderKey).takeIf { it >= 0 } ?: Int.MAX_VALUE }

/** Every key in the order shown. */
private fun Config.orderKeys(): List<String> = parts().map { it.orderKey } + hosts.map { it.orderKey } + services.map { it.orderKey } + ssh.map { it.orderKey }

/** This config with its lists sorted by [Config.order]. */
fun Config.arranged(): Config {
    if (order.isEmpty()) return this
    val place = order.withIndex().associate { (i, key) -> key to i }
    fun at(key: String) = place[key] ?: Int.MAX_VALUE
    return copy(hosts = hosts.sortedBy { at(it.orderKey) }, services = services.sortedBy { at(it.orderKey) }, ssh = ssh.sortedBy { at(it.orderKey) })
}

/** What is arranged together: the parts, all machines, all terminals, and the services of each machine. */
private fun Config.orderGroups(): List<List<String>> =
    listOf(parts().map { it.orderKey }, hosts.map { it.orderKey }, ssh.map { it.orderKey }) + services.groupBy({ it.hostId }, { it.orderKey }).values

/**
 * The order after [key] takes the place of [target], or null when the two don't belong together. Call it on the
 * config that is shown, agents' services included.
 */
fun Config.orderAfterMove(key: String, target: String): List<String>? {
    val group = orderGroups().firstOrNull { key in it && target in it } ?: return null
    if (key == target) return null
    val moved = group.toMutableList().apply { add(group.indexOf(target), removeAt(group.indexOf(key))) }.iterator()
    val shown = orderKeys().map { if (it in group) moved.next() else it }
    // What isn't shown right now, such as services of an agent that was removed, keeps its place after the rest.
    return shown + (order - shown.toSet())
}

/** The key before (-1) or after (+1) [key] among those it is arranged with, or null at the end. */
fun Config.orderNeighbour(key: String, step: Int): String? = orderGroups().firstOrNull { key in it }?.let { it.getOrNull(it.indexOf(key) + step) }
