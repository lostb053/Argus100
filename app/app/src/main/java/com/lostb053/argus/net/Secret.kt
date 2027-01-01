package com.lostb053.argus.net

import java.util.Base64
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

private const val HMAC = "HmacSHA256"

/** A key for one [purpose], made from the [secret] in an agent's pairing code: one block of HKDF-SHA256 (RFC 5869). */
internal fun derive(secret: String, salt: ByteArray, purpose: String): ByteArray =
    hmac(hmac(salt, Base64.getUrlDecoder().decode(secret)), purpose.toByteArray() + 1.toByte())

internal fun hmac(key: ByteArray, data: ByteArray): ByteArray = Mac.getInstance(HMAC).run {
    init(SecretKeySpec(key, HMAC))
    doFinal(data)
}
