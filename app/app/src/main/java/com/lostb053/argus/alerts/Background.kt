package com.lostb053.argus.alerts

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.ServiceType

private const val CHECK_MINUTES = 15L
private const val UPDATE_MINUTES = 12 * 60L

/** Services this phone has to watch itself. An agent keeps the uptime history of its own. */
internal fun Config.watchedByPhone(): Boolean = services.any { it.type != ServiceType.AGENT }

/** How often to work in the background, in minutes, or null when there is nothing to do. */
internal fun backgroundMinutes(cfg: Config, alerts: Boolean, updateCheck: Boolean): Long? = when {
    cfg.watchedByPhone() || (alerts && cfg.services.isNotEmpty()) -> CHECK_MINUTES
    updateCheck -> UPDATE_MINUTES
    else -> null
}
