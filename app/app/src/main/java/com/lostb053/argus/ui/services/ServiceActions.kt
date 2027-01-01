package com.lostb053.argus.ui.services

import androidx.compose.runtime.Immutable
import com.lostb053.argus.net.agent.ByItself
import com.lostb053.argus.net.agent.Control
import com.lostb053.argus.net.agent.Controls
import com.lostb053.argus.net.agent.Keeper
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.net.agent.OwnFix
import com.lostb053.argus.net.agent.ServiceAction
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** A log that is being looked at. [text] is null until it is there, and [well] is false when that didn't work. */
@Immutable
data class LogPage(val id: String, val text: String? = null, val well: Boolean = true)

/** The service [id] that a sheet is about. [doing] is what was asked for and isn't done yet. */
@Immutable
data class ServiceState(val id: String, val control: Control? = null, val doing: ServiceAction? = null, val outcome: Outcome? = null, val log: LogPage? = null)

/** Does for the sheet of a service what its agent can do. [find] looks for that agent, and [done] is called once something has changed. */
class ServiceActions(private val scope: CoroutineScope, private val find: (String) -> Keeper?, private val done: suspend () -> Unit) {
    private val _now = MutableStateFlow<ServiceState?>(null)
    val now: StateFlow<ServiceState?> = _now
    private var reading: Job? = null

    fun open(id: String) {
        _now.value = ServiceState(id)
        scope.launch { look(id) }
    }

    fun close() {
        reading?.cancel()
        _now.value = null
    }

    /** Changes what is known about [id], unless the sheet is about another one by now. */
    private fun put(id: String, change: (ServiceState) -> ServiceState) = _now.update { if (it?.id == id) change(it) else it }

    private suspend fun look(id: String) {
        val control = with(id) { Controls.fetch(it) }
        put(id) { it.copy(control = control) }
    }

    private suspend fun <T> with(id: String, ask: (Keeper) -> T?): T? = withContext(Dispatchers.IO) { find(id)?.let(ask) }

    fun act(action: ServiceAction, felt: (Boolean) -> Unit) = act(action, felt) { Controls.ask(it, action) }

    fun run(fix: OwnFix, felt: (Boolean) -> Unit) = act(ServiceAction.FIX, felt) { Controls.run(it, fix) }

    private fun act(action: ServiceAction, felt: (Boolean) -> Unit, ask: (Keeper) -> Outcome) {
        val id = _now.value?.takeIf { it.doing == null }?.id ?: return
        put(id) { it.copy(doing = action, outcome = null) }
        scope.launch {
            val outcome = with(id, ask) ?: gone
            put(id) { it.copy(doing = null, outcome = outcome) }
            felt(outcome.well)
            look(id)
            done()
        }
    }

    fun auto(what: ByItself) {
        val h = _now.value ?: return
        val id = h.id
        val before = h.control?.byItself ?: return
        fun show(value: ByItself) = put(id) { it.copy(control = it.control?.copy(byItself = value, gaveUp = false)) }
        if (what == before) return
        show(what)
        scope.launch {
            val outcome = with(id) { Controls.auto(it, what) } ?: gone
            if (!outcome.well) {
                show(before)
                put(id) { it.copy(outcome = outcome) }
            }
        }
    }

    /** Shows a log, and reads it anew every few seconds until [closeLog]. */
    fun read(log: String) {
        val id = _now.value?.id ?: return
        reading?.cancel()
        put(id) { it.copy(log = LogPage(log)) }
        reading = scope.launch {
            while (true) {
                val outcome = with(id) { Controls.log(it, log) } ?: gone
                put(id) { h -> if (h.log?.id == log) h.copy(log = LogPage(log, outcome.text, outcome.well)) else h }
                if (!outcome.well) break
                delay(AGAIN_MILLIS)
            }
        }
    }

    fun closeLog() {
        reading?.cancel()
        _now.update { it?.copy(log = null) }
    }

    private companion object {
        const val AGAIN_MILLIS = 5000L
        val gone = Outcome(false, "The agent can't be reached right now.")
    }
}
