package com.lostb053.argus.net

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Host
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.InetSocketAddress
import java.net.Socket

object Resolver {
    /**
     * Order a host's addresses: ones tied to the current Wi-Fi first, then by priority.
     * Addresses tied to a different Wi-Fi go last (only when the current Wi-Fi name is known).
     */
    fun ordered(host: Host, ssid: String?): List<Address> =
        host.addresses.filter { it.address.isNotBlank() }.sortedWith(
            compareBy<Address> {
                when {
                    it.ssid.isNotBlank() && ssid != null && it.ssid.equals(ssid, true) -> 0
                    it.ssid.isNotBlank() && ssid != null -> 2
                    else -> 1
                }
            }.thenBy { it.priority }
        )

    /** First address in order that accepts a TCP connection on [port]; falls back to the first in order. */
    suspend fun pick(host: Host, port: Int, ssid: String?, timeoutMs: Int = 1500): Pair<Address?, Boolean> =
        withContext(Dispatchers.IO) {
            val list = ordered(host, ssid)
            for (a in list) {
                if (reachable(a.address, port, timeoutMs)) return@withContext a to true
            }
            list.firstOrNull() to false
        }

    fun reachable(address: String, port: Int, timeoutMs: Int): Boolean = try {
        Socket().use { it.connect(InetSocketAddress(stripHost(address), port), timeoutMs) }
        true
    } catch (e: Exception) { false }

    /** Accept "192.168.1.10", "server.lan", or a pasted "http://server.lan/". */
    fun stripHost(address: String): String =
        address.trim().substringAfter("://").substringBefore("/").let {
            if (it.startsWith("[")) it.substringAfter("[").substringBefore("]") else it.substringBefore(":")
        }
}
