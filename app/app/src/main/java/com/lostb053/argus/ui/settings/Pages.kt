package com.lostb053.argus.ui.settings

/** What a page of the settings is about. */
internal enum class Topic(val title: String) {
    AGENT("Argus Agent"),
    CONNECT("Connect an agent"),
    MACHINES("Machines"),
    MACHINE("Machine"),
    SERVICES("Services"),
    SERVICE("Service"),
    ARRANGE_MACHINES("Arrange machines"),
    ARRANGE_SERVICES("Arrange services"),
    SNIPPETS("Terminal snippets"),
    ALERTS("Alerts"),
    NETWORK("VPN and networks"),
    OVERVIEW("Order of the overview"),
    BACKUP("Backup and reset"),
    ABOUT("About"),
}

/** One page, and the [id] of the machine, service or agent that it shows. */
internal data class Page(val topic: Topic, val id: String = "")

/**
 * The pages that are open, the one that is seen last. They are kept as text, one page to a line, so that Android can
 * keep them while the app is away. No text is the list that the settings start with.
 */
internal object Pages {
    fun of(path: String): List<Page> = path.lines().mapNotNull { line ->
        val topic = Topic.entries.firstOrNull { it.name == line.substringBefore(' ') }
        topic?.let { Page(it, line.substringAfter(' ', "")) }
    }

    fun open(path: String, page: Page): String = (path.lines().filter { it.isNotEmpty() } + "${page.topic.name} ${page.id}".trim()).joinToString("\n")

    fun back(path: String): String = path.substringBeforeLast('\n', "")
}
