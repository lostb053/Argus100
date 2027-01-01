package com.lostb053.argus.net.network

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.Build
import androidx.core.content.ContextCompat
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Store
import com.lostb053.argus.net.services.ServiceStatus
import java.net.InetAddress
import java.net.UnknownHostException

object WifiInfo {
    private fun manager(context: Context) = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager

    private fun ConnectivityManager.has(network: Network?, transport: Int): Boolean = getNetworkCapabilities(network)?.hasTransport(transport) == true

    /** Current Wi-Fi name, or null when not on Wi-Fi or when the name can't be read (no location permission). */
    @Suppress("DEPRECATION")
    fun currentSsid(context: Context): String? {
        val cm = manager(context)
        if (!cm.has(cm.activeNetwork, NetworkCapabilities.TRANSPORT_WIFI)) return null
        val wm = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        val ssid = wm.connectionInfo?.ssid?.trim('"') ?: return null
        if (ssid.isBlank() || ssid == "<unknown ssid>") return null
        return ssid
    }

    /** Whether Android lets Argus reach other devices on the network the phone is on. Before Android 17 any app may. */
    fun mayReachLocalNetwork(context: Context): Boolean = Build.VERSION.SDK_INT < Build.VERSION_CODES.CINNAMON_BUN ||
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_LOCAL_NETWORK) == PackageManager.PERMISSION_GRANTED

    /** On one that this is about: neither mobile data nor a VPN is. */
    private fun onLocalNetwork(cm: ConnectivityManager): Boolean =
        cm.allNetworks.any { cm.has(it, NetworkCapabilities.TRANSPORT_WIFI) || cm.has(it, NetworkCapabilities.TRANSPORT_ETHERNET) }

    fun onVpn(context: Context): Boolean = vpns(manager(context)).isNotEmpty()

    private fun vpns(cm: ConnectivityManager): List<Network> = cm.allNetworks.filter { cm.has(it, NetworkCapabilities.TRANSPORT_VPN) }

    /**
     * Why nothing at home answered in the results [st], or null when something did or should have. It also remembers what
     * this round shows: a network everything is reached from without a VPN, and that a VPN is what reaches it.
     * It may look up a name, so don't call it on the main thread.
     */
    fun lookAround(context: Context, store: Store, cfg: Config, st: Map<String, ServiceStatus>): Away? {
        val cm = manager(context)
        val vpn = vpns(cm).isNotEmpty()
        val ssid = currentSsid(context)
        val here = networkId(cm, ssid)
        val answered = Away.answered(cfg, st)
        if (answered && !vpn && here != null) store.addHome(here)
        if (answered && vpn && !store.vpnWorked && homeAddress(cfg, st)?.let { throughVpn(cm, it) } == true) store.vpnWorked = true
        val home = here != null && here in store.homes || cfg.hosts.any { h -> h.addresses.any { it.ssid.isNotBlank() && it.ssid.equals(ssid, true) } }
        return Away.judge(
            answered,
            online = cm.activeNetwork != null,
            vpn = vpn,
            home = home,
            vpnWorked = store.vpnWorked || cfg.vpnTunnel.isNotBlank(),
            allowed = !onLocalNetwork(cm) || mayReachLocalNetwork(context),
        )
    }

    /** The network the phone is on, or null on mobile data. */
    fun networkId(context: Context): String? = networkId(manager(context), currentSsid(context))

    /** How something would travel to [ip] from here. [homes] and [strangers] are networks that somebody was asked about, by their IDs. */
    fun road(context: Context, ip: InetAddress, homes: Set<String>, strangers: Set<String>): Road {
        val cm = manager(context)
        return when {
            ip.isLoopbackAddress -> Road.TUNNEL
            !Away.isPrivate(ip.hostAddress.orEmpty().substringBefore('%')) -> Road.OUTSIDE
            // Android asks the VPN's routes first, also for what is on the same Wi-Fi.
            vpns(cm).any { vpn -> cm.getLinkProperties(vpn)?.routes.orEmpty().any { it.matches(ip) } } -> Road.TUNNEL
            else -> when (networkId(context)) {
                null, in strangers -> Road.OUTSIDE
                in homes -> Road.HOME
                else -> Road.NEW
            }
        }
    }

    /** An address at home that answered. */
    private fun homeAddress(cfg: Config, st: Map<String, ServiceStatus>): String? =
        cfg.services.mapNotNull { st[it.id] }.filter { it.answered }.mapNotNull { it.url }.firstOrNull(Away::isPrivate)

    /** What tells the current network from others: the Wi-Fi's name if it can be read, or else its routers. Null on mobile data. */
    private fun networkId(cm: ConnectivityManager, ssid: String?): String? {
        if (ssid != null) return KeyRoad.WIFI + ssid
        val network = cm.activeNetwork
        if (!cm.has(network, NetworkCapabilities.TRANSPORT_WIFI) && !cm.has(network, NetworkCapabilities.TRANSPORT_ETHERNET)) return null
        val routers = cm.getLinkProperties(network)?.routes.orEmpty().filter { it.isDefaultRoute }.mapNotNull { it.gateway?.hostAddress?.substringBefore('%') }
        return routers.distinct().sorted().ifEmpty { null }?.joinToString(" ")
    }

    /** Whether [address] can only have answered through the VPN: there is no other way from mobile data, or the VPN has a route just for it. */
    private fun throughVpn(cm: ConnectivityManager, address: String): Boolean {
        if (!onLocalNetwork(cm)) return true
        val ip = try {
            InetAddress.getByName(Resolver.stripHost(address))
        } catch (_: UnknownHostException) {
            return false
        }
        return vpns(cm).any { vpn -> cm.getLinkProperties(vpn)?.routes.orEmpty().any { !it.isDefaultRoute && it.matches(ip) } }
    }

    /** Calls [changed] whenever the phone moves to another network or a VPN comes on or goes off, until the result is called. */
    fun watch(context: Context, changed: () -> Unit): () -> Unit {
        val cm = manager(context)
        val callback = object : ConnectivityManager.NetworkCallback() {
            private var now: Network? = cm.activeNetwork
            override fun onAvailable(network: Network) {
                if (network != now) {
                    now = network
                    changed()
                }
            }
            override fun onLost(network: Network) {
                now = null
                changed()
            }
        }
        cm.registerDefaultNetworkCallback(callback)
        return { cm.unregisterNetworkCallback(callback) }
    }
}
