package com.lostb053.argus.ssh

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import java.util.UUID

data class TermTab(val id: String, val targetId: String, val title: String, val subtitle: String, val session: SshSession)

/** Open terminal tabs. Lives for the whole app process, so sessions survive leaving the screen. */
object Sessions {
    private val _tabs = MutableStateFlow<List<TermTab>>(emptyList())
    val tabs: StateFlow<List<TermTab>> = _tabs
    private val _active = MutableStateFlow<String?>(null)
    val active: StateFlow<String?> = _active

    fun add(ctx: Context, targetId: String, title: String, subtitle: String, session: SshSession): TermTab {
        val n = _tabs.value.count { it.targetId == targetId }
        val tab = TermTab(UUID.randomUUID().toString(), targetId, if (n == 0) title else "$title (${n + 1})", subtitle, session)
        _tabs.value = _tabs.value + tab
        _active.value = tab.id
        KeepAliveService.sync(ctx)
        return tab
    }

    fun select(id: String) {
        _active.value = id
    }

    fun close(ctx: Context, id: String) {
        val list = _tabs.value
        val idx = list.indexOfFirst { it.id == id }
        if (idx < 0) return
        list[idx].session.close()
        val rest = list.filterNot { it.id == id }
        _tabs.value = rest
        if (_active.value == id) _active.value = rest.getOrNull((idx - 1).coerceAtLeast(0))?.id ?: rest.firstOrNull()?.id
        KeepAliveService.sync(ctx)
    }

    fun closeAll(ctx: Context) {
        _tabs.value.forEach { it.session.close() }
        _tabs.value = emptyList()
        _active.value = null
        KeepAliveService.sync(ctx)
    }
}
