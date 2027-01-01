package com.lostb053.argus.ui.common

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * Remembers whether the person who holds the phone has shown that it is theirs. [now] is a clock in milliseconds that
 * goes on while the phone sleeps.
 */
class Guard(wanted: Boolean, private val now: () -> Long) {
    /** Whether that is asked for when the app opens. */
    var wanted by mutableStateOf(wanted)
        private set

    /** The app shows something. */
    var open by mutableStateOf(!wanted)
        private set

    /** The terminals can be seen. */
    var shell by mutableStateOf(false)
        private set

    private var shownAt: Long? = null
    private var leftAt: Long? = null

    /** Shown just now, so there is no need to ask again. */
    val fresh: Boolean get() = shownAt?.let { now() - it < FRESH_MILLIS } == true

    fun shown() {
        shownAt = now()
        open = true
    }

    fun enterShell() {
        shell = true
    }

    fun want(on: Boolean) {
        wanted = on
        if (!on) open = true
    }

    fun left() {
        leftAt = now()
    }

    fun back() {
        if ((leftAt ?: return).let { now() - it < AWAY_MILLIS }) return
        leftAt = null
        shownAt = null
        shell = false
        open = !wanted
    }

    companion object {
        /** Long enough to do a few things in a row. */
        const val FRESH_MILLIS = 2 * 60_000L

        /** Long enough to pick a file or to copy something from another app. */
        const val AWAY_MILLIS = 60_000L
    }
}
