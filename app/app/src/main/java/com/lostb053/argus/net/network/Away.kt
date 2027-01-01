package com.lostb053.argus.net.network

import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.net.services.ServiceStatus

/** Why the phone can't see anything at home. Then nothing is known about it, rather than all of it being down. */
enum class Away {
    /** The phone has no connection at all. */
    OFFLINE,

    /** Android 17 and newer only let it reach the network it is on when somebody has allowed that. */
    NOT_ALLOWED,

    /** It has reached its services through a VPN before, and that is off now. */
    VPN_OFF,

    /** It is on a network they can't be reached from. */
    ELSEWHERE,
    ;

    companion object {
        /**
         * Null when something [answered], or when silence means trouble: the VPN is on, or the phone is on a network
         * it has reached its services from before. [allowed] is whether Android lets it reach the network it is on.
         */
        fun judge(answered: Boolean, online: Boolean, vpn: Boolean, home: Boolean, vpnWorked: Boolean, allowed: Boolean = true): Away? = when {
            answered -> null
            !online -> OFFLINE
            !allowed -> NOT_ALLOWED
            vpn || home -> null
            vpnWorked -> VPN_OFF
            else -> ELSEWHERE
        }

        /** Marks what is out of sight because the phone is [away], in the results [st] of one round. */
        fun hide(away: Away?, cfg: Config, st: Map<String, ServiceStatus>): Map<String, ServiceStatus> {
            if (away == null) return st
            val hidden = cfg.services.filter { away == OFFLINE || atHome(cfg.host(it.hostId)) }.map { it.id }.toSet()
            return st.mapValues { (id, s) -> if (id in hidden && !s.answered) s.copy(hidden = true, error = null) else s }
        }

        /** The services that can only be reached at home or through a VPN. */
        fun answered(cfg: Config, st: Map<String, ServiceStatus>): Boolean {
            val home = cfg.services.filter { atHome(cfg.host(it.hostId)) }
            return home.isEmpty() || home.any { st[it.id]?.answered == true }
        }

        /** Whether [cfg] has anything on a home network, or in a VPN, to look for. */
        fun looksAtHome(cfg: Config): Boolean = cfg.hosts.any { h -> h.addresses.any { isPrivate(it.address) } }

        /** It has no address that the whole Internet can reach. */
        private fun atHome(host: Host?): Boolean = host != null && host.addresses.isNotEmpty() && host.addresses.all { isPrivate(it.address) }

        private val PRIVATE_NAME = Regex("""[^.]+|.+\.(local|lan|home|internal|home\.arpa|localdomain|ts\.net)""", RegexOption.IGNORE_CASE)
        private val PRIVATE_V4 = Regex("""(10|127|169\.254|192\.168|172\.(1[6-9]|2\d|3[01])|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\..+""")
        private val PRIVATE_V6 = Regex("""::1|f[cd][0-9a-f]{2}:.*|fe[89ab][0-9a-f]:.*""", RegexOption.IGNORE_CASE)

        /** A home network's address or name, or one inside a VPN. */
        fun isPrivate(address: String): Boolean {
            val a = Resolver.stripHost(address)
            return when {
                a.contains(':') -> PRIVATE_V6.matches(a)
                a.all { it.isDigit() || it == '.' } -> PRIVATE_V4.matches(a)
                else -> PRIVATE_NAME.matches(a)
            }
        }
    }
}
