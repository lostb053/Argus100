package com.lostb053.argus.net.network

import android.content.Context
import com.lostb053.argus.data.Store
import com.lostb053.argus.net.services.KeyGuard
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import okhttp3.Interceptor
import okhttp3.Response
import java.io.IOException
import java.net.InetAddress

/** How a request would travel from here. */
enum class Road {
    /** Through a VPN, or within the phone. */
    TUNNEL,

    /** Over a network that somebody has said is theirs. */
    HOME,

    /** Over one that nobody was asked about yet. */
    NEW,

    /** Over somebody else's, or over the Internet. */
    OUTSIDE,
}

/** What was sent would have been readable on the way. */
class OpenRoadException(message: String) : IOException(message)

/**
 * Lets keys and logins travel without HTTPS only at home or through a VPN. Anywhere else, whoever runs the network could
 * read them, or answer in the place of the service. As a network interceptor this knows the address that is connected.
 */
internal object KeyRoad : Interceptor {
    private val names = setOf("apikey", "t", "token", "p")

    /** How things go to an address from where the phone is now. */
    @Volatile var road: (InetAddress) -> Road = { if (it.isLoopbackAddress) Road.TUNNEL else Road.OUTSIDE }

    private val _asks = MutableStateFlow<String?>(null)

    /** The network that somebody should say something about, by its ID. See [WifiInfo.networkId]. */
    val asks: StateFlow<String?> = _asks

    /** The network the phone is on, for the question. */
    @Volatile private var here: () -> String? = { null }

    override fun intercept(chain: Interceptor.Chain): Response {
        val r = chain.request()
        val secret = r.body != null || KeyGuard.secrets.any { r.header(it) != null } || r.url.queryParameterNames.any { it in names }
        if (secret && !r.isHttps) chain.connection()?.route()?.socketAddress?.address?.let { check(it, r.url.host) }
        return chain.proceed(r)
    }

    internal fun check(address: InetAddress, host: String) {
        when (road(address)) {
            Road.TUNNEL, Road.HOME -> return
            Road.NEW -> {
                _asks.value = here()
                throw OpenRoadException("the key wasn't sent, because this network is new")
            }
            Road.OUTSIDE -> throw OpenRoadException(
                if (Away.isPrivate(address.hostAddress.orEmpty())) {
                    "the key wasn't sent, because this network isn't yours"
                } else {
                    "the key wasn't sent, because $host is on the Internet and has no HTTPS"
                },
            )
        }
    }

    fun start(context: Context, store: Store) {
        val app = context.applicationContext
        here = { WifiInfo.networkId(app) }
        road = { WifiInfo.road(app, it, store.keyHomes, store.keyStrangers) }
    }

    fun answered() {
        _asks.value = null
    }

    /** What a person calls the network with this ID. */
    fun nameOf(id: String): String = if (id.startsWith(WIFI)) id.removePrefix(WIFI) else "the network with the router $id"

    const val WIFI = "wifi "
}
