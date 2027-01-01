package com.lostb053.argus.net.services

import java.net.URLEncoder
import java.security.MessageDigest
import java.security.SecureRandom

/** Subsonic API (Navidrome) token auth. */
object Subsonic {
    /**
     * Query string for an authenticated Subsonic call. The protocol defines the token as md5(password + salt),
     * so MD5 is required by the server here; it is not used to protect anything stored by this app.
     */
    fun authQuery(user: String, pass: String): String {
        val salt = ByteArray(8).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val token = MessageDigest.getInstance("MD5") // NOSONAR: mandated by the Subsonic API
            .digest((pass + salt).toByteArray()).joinToString("") { "%02x".format(it) }
        return "u=${URLEncoder.encode(user, "UTF-8")}&t=$token&s=$salt&v=1.16.1&c=argus&f=json"
    }
}
