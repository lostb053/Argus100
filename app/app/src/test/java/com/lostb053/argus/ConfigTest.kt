package com.lostb053.argus

import com.lostb053.argus.data.Config
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ConfigTest {
    @Test fun jsonRoundTrip() {
        val c = sampleConfig()
        assertEquals(c, Config.fromJson(c.toJson()))
    }

    @Test fun startsWithNothingSetUp() {
        val c = Config.empty()
        assertTrue(c.hosts.isEmpty() && c.services.isEmpty() && c.ssh.isEmpty())
    }

    @Test fun olderConfigsGetNothingAdded() {
        val c = sampleConfig()
        assertEquals(c, Config.fromJson(JSONObject(c.toJson().toString()).put("defaultsVersion", 1)))
    }
}
