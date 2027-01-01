package com.lostb053.argus.net.agent

import okhttp3.OkHttpClient
import java.net.InetAddress
import java.net.Socket
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.X509TrustManager

/** An agent has another certificate than the one that was paired. */
class OtherAgentException : CertificateException("This is not the agent that was paired")

/**
 * Connects to an agent by the key of its certificate, which was in the pairing code. No authority vouches for that
 * certificate, since the agent made it itself. A login from such an agent is its token, a dot, and that fingerprint.
 */
object Pin {
    /** Asked for in the handshake, so that the agent answers with its own certificate, also where browsers get another. */
    private const val SERVER_NAME = "argus-agent.internal"
    private const val HASH_BYTES = 32

    /** How a request names the fingerprint. It is never sent. */
    internal const val HEADER = "Argus-Pin"

    private val clients = ConcurrentHashMap<String, OkHttpClient>()

    fun join(token: String, fingerprint: String): String = "$token.$fingerprint"

    /** The token of a [login], and the fingerprint if it has one. */
    fun split(login: String): Pair<String, String?> {
        val print = login.trim().substringAfterLast('.', "")
        val bytes = try {
            Base64.getUrlDecoder().decode(print).size
        } catch (_: IllegalArgumentException) {
            0
        }
        return if (bytes == HASH_BYTES) login.trim().dropLast(print.length + 1) to print else login.trim() to null
    }

    fun of(certificate: X509Certificate): String =
        Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(certificate.publicKey.encoded))

    /** [like], but it only ever talks to the agent with that [fingerprint]. */
    internal fun client(fingerprint: String, like: OkHttpClient): OkHttpClient = clients.getOrPut(fingerprint) {
        @android.annotation.SuppressLint("CustomX509TrustManager")
        val only = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = throw CertificateException()
            override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
                if (chain.isEmpty() || of(chain[0]) != fingerprint) throw OtherAgentException()
            }
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }
        val tls = SSLContext.getInstance("TLS").apply { init(null, arrayOf(only), null) }
        // The key says who it is, not the name.
        like.newBuilder().sslSocketFactory(Named(tls.socketFactory), only).hostnameVerifier { _, _ -> true }.followRedirects(false).build()
    }

    /** Asks for [SERVER_NAME] wherever the agent is. */
    private class Named(private val real: SSLSocketFactory) : SSLSocketFactory() {
        override fun createSocket(s: Socket, host: String, port: Int, autoClose: Boolean): Socket = real.createSocket(s, SERVER_NAME, port, autoClose)
        override fun getDefaultCipherSuites(): Array<String> = real.defaultCipherSuites
        override fun getSupportedCipherSuites(): Array<String> = real.supportedCipherSuites

        // OkHttp only ever wraps a socket that is connected.
        override fun createSocket(host: String, port: Int): Socket = throw UnsupportedOperationException()
        override fun createSocket(host: String, port: Int, localHost: InetAddress, localPort: Int): Socket = throw UnsupportedOperationException()
        override fun createSocket(host: InetAddress, port: Int): Socket = throw UnsupportedOperationException()
        override fun createSocket(address: InetAddress, port: Int, localAddress: InetAddress, localPort: Int): Socket = throw UnsupportedOperationException()
    }
}
