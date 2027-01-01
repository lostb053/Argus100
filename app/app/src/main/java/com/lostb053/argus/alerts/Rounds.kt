package com.lostb053.argus.alerts

import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Report

/** Works out what is new in one round of looking, from what was known after the one before. */
internal object Rounds {
    /** Ends the key of an agent that answers, but not with what it knows. */
    private const val UNREAD = "unread"

    /** What is wrong with the services, by their ID. [states] is for the next round. */
    data class Services(val down: Set<String>, val back: Set<String>, val states: Map<String, Boolean>)

    /**
     * From how services were [before] and are [now]. Those in [quiet] are paused, or down only because their machine is:
     * they stay as they were, so that it is said later if it still holds then.
     */
    fun services(before: Map<String, Boolean>, now: Map<String, Boolean>, quiet: Set<String>, known: Set<String>): Services {
        val heard = now.filterKeys { it !in quiet }
        return Services(
            down = heard.filter { (id, up) -> !up && before[id] != false }.keys,
            back = heard.filter { (id, up) -> up && before[id] == false }.keys,
            states = before.filterKeys { it in known } + heard,
        )
    }

    /** What the agents find wrong, in words by its key on this phone. [open] is for the next round. */
    data class Problems(val fresh: Map<String, String>, val over: Map<String, String>, val open: Map<String, String>)

    /** One agent of this phone. [report] is null when it couldn't be read. [own] are the services that the phone checks itself, by the agent's keys. */
    data class Said(val name: String, val report: Report?, val own: Set<String> = emptySet(), val reachable: Boolean = true)

    /**
     * Each agent is judged by itself, by its ID. What one said that can't be read now still holds, and with the second
     * time in a row that is a problem of its own. One that isn't in [agents] any more is forgotten.
     */
    fun problems(before: Map<String, String>, agents: Map<String, Said>): Problems {
        val (fresh, over, open) = List(3) { linkedMapOf<String, String>() }
        agents.forEach { (id, said) ->
            val was = before.filterKeys { it.startsWith("$id/") }
            val (missed, unread) = "$id/$UNREAD:once" to "$id/$UNREAD"
            val report = said.report
            if (report == null) {
                // One that is down is said to be that already, and no longer answers.
                if (!said.reachable) {
                    open += was - missed - unread
                    return@forEach
                }
                open += was
                if (missed !in was && unread !in was) {
                    open[missed] = ""
                    return@forEach
                }
                if (unread !in was) fresh[unread] = "${said.name} answers, but can't be read. Pair this phone with it again if that lasts."
                open -= missed
                open[unread] = was[unread] ?: fresh.getValue(unread)
                return@forEach
            }
            val now = report.problems.filter { it.key !in said.own && it.key !in report.paused }.associate { "$id/${it.key}" to it.text }
            fresh += now.filterKeys { it !in was }
            // Of what is paused it isn't known whether it is over.
            val paused = was.filterKeys { k -> k.removePrefix("$id/").let { it in report.paused || "machine:${it.substringBefore(':')}" in report.paused } }
            over += was.filterKeys { k -> k !in now && k !in paused && k != missed && k.removePrefix("$id/") !in said.own }
            open += paused + now
        }
        return Problems(fresh, over, open)
    }

    /** The agent's keys of the services that need no word of their own, because it says enough about them already. */
    fun covered(report: Report): Set<String> = report.paused.filter { it.startsWith("${Eye.SERVICE}:") }.toSet() + report.problems.flatMap { it.covers }
}
