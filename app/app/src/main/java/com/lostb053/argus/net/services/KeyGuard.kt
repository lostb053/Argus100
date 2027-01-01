package com.lostb053.argus.net.services

import okhttp3.HttpUrl
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.Response
import java.io.IOException

/**
 * Keeps keys and logins with the computer they are meant for. When a service redirects to another one, OkHttp itself
 * leaves out the Authorization header only. As a network interceptor this sees every single request on the way.
 */
internal object KeyGuard : Interceptor {
    val secrets = listOf("X-Api-Key", "Authorization")

    override fun intercept(chain: Interceptor.Chain): Response {
        if (leaks(chain.call().request().url, chain.request())) {
            throw IOException("It redirects to another address, which must not get the login or key")
        }
        return chain.proceed(chain.request())
    }

    /** Whether [hop], on the way from [asked], takes something secret to another computer, or from HTTPS to plain HTTP. */
    fun leaks(asked: HttpUrl, hop: Request): Boolean {
        val elsewhere = hop.url.host != asked.host || asked.isHttps && !hop.url.isHttps
        return elsewhere && (hop.body != null || secrets.any { hop.header(it) != null })
    }
}
