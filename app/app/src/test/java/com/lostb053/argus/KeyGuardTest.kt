package com.lostb053.argus

import com.lostb053.argus.net.services.KeyGuard
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class KeyGuardTest {
    private val asked = "http://192.168.1.10:8989/api".toHttpUrl()

    private fun get(url: String, header: String = "X-Api-Key") = Request.Builder().url(url).header(header, "0123").build()

    @Test fun keysStayWithTheirComputer() {
        val elsewhere = "http://192.168.1.66/api"
        assertTrue(KeyGuard.leaks(asked, get(elsewhere)))
        assertTrue(KeyGuard.leaks(asked, get(elsewhere, "Authorization")))
        assertTrue(KeyGuard.leaks(asked, Request.Builder().url(elsewhere).post("password".toRequestBody()).build()))
        assertTrue(KeyGuard.leaks("https://nas/api".toHttpUrl(), get("http://nas/api")))
    }

    @Test fun otherRedirectsAreFollowed() {
        assertFalse(KeyGuard.leaks(asked, get("https://192.168.1.10/api")))
        assertFalse(KeyGuard.leaks(asked, get("http://192.168.1.66/login", "Accept")))
    }
}
