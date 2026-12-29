package com.lostb053.argus.browser

/** An address without its scheme, as host and port, and the path without a slash at its end. */
private fun split(url: String): Pair<String, String> {
    val rest = url.substringAfter("://").substringBefore('?').substringBefore('#')
    return rest.substringBefore('/').lowercase() to rest.substringAfter('/', "").trimEnd('/')
}

private fun within(path: String, base: String) = base.isEmpty() || path == base || path.startsWith("$base/")

/**
 * Whether a tab at the address [at] shows the service at [wanted], on one of its pages. Services may share a host and
 * port and differ only in the path: then the tab belongs to the one of [all] whose path fits best.
 */
internal fun shows(at: String, wanted: String, all: List<String>): Boolean {
    val (place, path) = split(at)
    val (home, base) = split(wanted)
    if (place != home || !within(path, base)) return false
    return all.map(::split).none { (h, p) -> h == home && p.length > base.length && within(path, p) }
}
