package com.lostb053.argus

import com.lostb053.argus.data.Address
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.Host
import com.lostb053.argus.data.Service
import com.lostb053.argus.data.ServiceType
import com.lostb053.argus.net.agent.Agent
import com.lostb053.argus.net.agent.AgentServices
import com.lostb053.argus.net.agent.Login
import com.lostb053.argus.net.agent.PairingCode
import com.lostb053.argus.net.agent.Pin
import com.lostb053.argus.net.services.ServiceStatus
import com.lostb053.argus.net.services.StatusChecker
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.GeneralSecurityException
import java.util.Base64

class AgentServicesTest {
    private companion object {
        const val SONARR = "sonarr"
        const val RADARR = "radarr"
        const val FILES = "files"
        const val AG_SONARR = "ag:sonarr"
        const val AG_FILES = "ag:files"
        const val NEW_URL = "http://new"
        const val AGENT = "ag"
        const val MY_PC = "mypc"
        const val PC_NAME = "My PC"
        const val PC_VPN = "10.8.0.4"
        const val PC_LAN = "192.168.1.1"
    }

    // Trimmed from a real argus-agent /v1/services response.
    private val body = """
        {"hosts":[{"id":"pc","name":"PC (Docker)","addresses":[{"label":"Home LAN","address":"192.168.1.1","priority":1}]},
                  {"id":"nas","name":"NAS","addresses":[{"label":"LAN","address":"192.168.1.9","priority":1}]}],
         "services":[
          {"id":"sonarr","name":"Sonarr","type":"sonarr","host":"pc","scheme":"http","port":8989,"path":"/sonarr","hasKey":true,
           "status":{"online":true,"down":false,"checkedAt":"2026-12-22T14:08:48+01:00","httpCode":200,"latencyMs":9,"via":"Home LAN"},
           "uptime":{"day":0.5,"week":1,"month":1,"buckets":[null,0.5,1]}},
          {"id":"radarr","name":"Radarr","type":"radarr","host":"pc","scheme":"http","port":7878,"path":"/radarr","hasKey":false},
          {"id":"files","name":"Files","type":"somethingnew","host":"nas","scheme":"https","port":443,"path":"","hasKey":false,
           "status":{"online":false,"down":true,"checkedAt":"2026-12-22T14:08:48+01:00","error":"connection refused"},
           "uptime":{"day":null,"week":0,"month":0,"buckets":[null,null,null]}}],
         "keysShared":true,"canManage":false}
    """.trimIndent()

    private val pc = Host(MY_PC, PC_NAME, listOf(Address("WireGuard", PC_VPN, 1), Address("LAN", PC_LAN, 2)))
    private val agent = Service(AGENT, "Argus Agent", ServiceType.AGENT, MY_PC, port = 7780, apiKey = "token")
    private fun config(vararg s: Service) = Config(listOf(pc), listOf(agent) + s, emptyList())

    @Test fun parsesServices() {
        val c = AgentServices.parse(body)
        assertEquals(listOf(SONARR, RADARR, FILES), c.services.map { it.id })
        assertEquals(ServiceType.GENERIC, c.services[2].type) // a type this version doesn't know
        assertEquals(0.5f, c.uptime.getValue(SONARR).day)
        assertEquals(listOf(null, 0.5f, 1f), c.uptime.getValue(SONARR).buckets)
        assertNull(c.uptime.getValue(FILES).day)
        assertEquals("connection refused", c.status.getValue(FILES).error)
        assertFalse(RADARR in c.status)
        assertTrue(c.keysShared)
    }

    @Test fun mergesUnderTheHostsAlreadyKnown() {
        val c = AgentServices.parse(body).copy(keys = mapOf(SONARR to "k"))
        val m = AgentServices.merge(config(), mapOf(AGENT to c))
        assertEquals(listOf(AGENT, AG_SONARR, "ag:radarr", AG_FILES), m.config.services.map { it.id })
        val sonarr = m.config.services[1]
        assertEquals(MY_PC, sonarr.hostId) // same address, so the same host
        assertEquals("k", sonarr.apiKey)
        assertEquals(listOf(PC_NAME, "NAS"), m.config.hosts.map { it.name })
        assertEquals("ag:nas", m.config.services[3].hostId)
        assertTrue(m.status.getValue(AG_SONARR).online)
        // Without an answer from the agent nothing changes.
        assertEquals(config(), AgentServices.merge(config(), emptyMap()).config)
    }

    @Test fun trustsAnAgentThatJustAnswered() {
        val m = AgentServices.merge(config(), mapOf(AGENT to AgentServices.parse(body)))
        // Radarr has no result yet, so the phone has to check it.
        assertEquals(setOf(AG_SONARR, AG_FILES), AgentServices.checkedBy(setOf(AGENT), m).keys)
        assertTrue(AgentServices.checkedBy(emptySet(), m).isEmpty())
        // The agent may reach what the phone can't, but only what it says now counts.
        val silent = ServiceStatus(false, url = NEW_URL, error = "no answer in time")
        assertEquals(true to NEW_URL, AgentServices.seenBy(setOf(AGENT), m, AG_SONARR, silent).let { it.online to it.url })
        assertEquals(silent, AgentServices.seenBy(emptySet(), m, AG_SONARR, silent))
        assertEquals(silent, AgentServices.seenBy(setOf(AGENT), m, AG_FILES, silent))
        // An agent that is up but says nothing leaves it open, unless the machine itself refuses or something answers.
        fun mute(id: String, s: ServiceStatus) = AgentServices.seenBy(emptySet(), m, id, s, setOf(AGENT))
        assertEquals(silent.copy(hidden = true, error = null), mute(AG_SONARR, silent))
        listOf(silent.copy(error = StatusChecker.REFUSED), silent.copy(httpCode = 502, error = "error 502"), ServiceStatus(true)).forEach {
            assertEquals(it, mute(AG_SONARR, it))
        }
        assertEquals("the phone's own", silent, mute("s1", silent))
        val before = ServiceStatus(true, url = "http://old", details = listOf("version" to "4"))
        val up = AgentServices.withoutAsking(m.status.getValue(AG_SONARR), before, NEW_URL)
        assertEquals(listOf(true, 9L, NEW_URL, before.details), listOf(up.online, up.latencyMs, up.url, up.details))
        val down = AgentServices.withoutAsking(m.status.getValue(AG_FILES), before, NEW_URL)
        assertEquals(listOf(false, "connection refused", emptyList<Any>()), listOf(down.online, down.error, down.details))
    }

    @Test fun ownServicesWinAndCanBeHandedOver() {
        val withKey = Service("s1", "Sonarr", ServiceType.SONARR, MY_PC, port = 8989, path = "sonarr/", apiKey = "mine")
        val noKey = Service("r1", "Radarr", ServiceType.RADARR, MY_PC, port = 7878, path = "/radarr")
        val other = Service("x1", "Other", ServiceType.GENERIC, MY_PC, port = 1234)
        val cfg = config(withKey, noKey, other)
        val c = AgentServices.parse(body)
        val m = AgentServices.merge(cfg, mapOf(AGENT to c))
        assertEquals(listOf(AGENT, "s1", "r1", "x1", AG_FILES), m.config.services.map { it.id })
        // The key exists only on the phone, so that service is not offered for removal.
        assertEquals(listOf("r1"), AgentServices.replaceable(cfg, c).map { it.id })
        assertEquals(listOf("s1", "r1"), AgentServices.replaceable(cfg, c.copy(keys = mapOf(SONARR to "k"))).map { it.id })
    }

    @Test fun addsTheAgentsTerminals() {
        val list = JSONObject(body)
            .put("terminalHosts", JSONArray("""[{"id":"ssh-2","name":"Pi","addresses":[{"label":"","address":"pi.lan","priority":1}]}]"""))
            .put(
                "ssh",
                JSONArray(
                    """[{"id":"ssh-1","name":"PC","host":"pc","port":22,"username":"me"},{"id":"ssh-2","name":"Pi","host":"ssh-2","port":2222,"username":"pi"}]""",
                ),
            )
        val c = AgentServices.parse(list.toString()).copy(keys = mapOf(SONARR to "k", "ssh:ssh-1" to "PEM"))
        assertEquals(1, c.apiKeyCount)
        val cfg = AgentServices.addTerminals(config(), c)
        assertEquals(listOf(PC_NAME, "Pi"), cfg.hosts.map { it.name })
        val (onPc, onPi) = cfg.ssh
        assertEquals(listOf(MY_PC, "me", "PEM", true), listOf(onPc.hostId, onPc.username, onPc.privateKey, onPc.savePassword))
        assertEquals(listOf(cfg.hosts[1].id, 2222, "", false), listOf(onPi.hostId, onPi.port, onPi.privateKey, onPi.savePassword))
        // Scanning again changes nothing, and a login saved on the phone stays.
        assertEquals(cfg, AgentServices.addTerminals(cfg, c))
        val own = cfg.copy(ssh = listOf(onPc.copy(privateKey = "", password = "pw")))
        assertEquals("", AgentServices.addTerminals(own, c).ssh[0].privateKey)
        // An older agent offers none.
        assertEquals(config(), AgentServices.addTerminals(config(), AgentServices.parse(body)))
    }

    @Test fun cacheKeepsTheListAndKeys() {
        val c = AgentServices.parse(body).copy(keys = mapOf(SONARR to "k"))
        val back = AgentServices.fromCache(AgentServices.toCache(mapOf(AGENT to c))).getValue(AGENT)
        assertEquals(c.services, back.services)
        assertEquals("k", back.keys[SONARR])
        assertTrue(back.status.isEmpty()) // too old to show
        assertTrue(AgentServices.fromCache(null).isEmpty())
        assertTrue(AgentServices.fromCache("{broken").isEmpty())
    }

    /** The same numbers are in argus-agent's TestKeysVector, so both sides derive the same key. */
    @Test fun opensSharedKeys() {
        fun b64(value: Int, size: Int) = Base64.getEncoder().encodeToString(ByteArray(size) { value.toByte() })
        fun secret(value: Int) = Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(32) { value.toByte() })
        val sealed = JSONObject().put("v", 1).put("salt", b64(2, 16)).put("nonce", b64(3, 12))
            .put("data", "vFVvm2Qyfen4gc+nhxbv/CbN4eegyfuPahbcLILMAAI=").toString()
        assertEquals(mapOf(SONARR to "abc"), AgentServices.openKeys(sealed, secret(1)))
        assertThrows(GeneralSecurityException::class.java) { AgentServices.openKeys(sealed, secret(9)) }
        val log = JSONObject(sealed).put("data", "FgLed2LhbbuQjJ16Bxv+LSjayUYXa9liNvPPJu3kPEP8").toString()
        assertEquals("Listening on 8989", AgentServices.unseal(log, secret(1), "argus-agent log v1"))
        assertThrows("a log isn't taken for keys", GeneralSecurityException::class.java) { AgentServices.openKeys(log, secret(1)) }
    }

    private val link = "argus-agent://pair?addr=192.168.1.1%7CEthernet&addr=10.8.0.4%7Cwg%201&name=My%20PC&port=7780&secret=AQEB&token=a%2Bb%2Fc%3D%26d&v=1"

    private val print = "A".repeat(43)
    private val link2 = "argus-agent://pair?addr=192.168.1.1%7CEthernet&code=x-_y&fp=$print&name=My%20PC&port=7780&v=2"

    private fun code() = requireNotNull(PairingCode.parse(link))

    @Test fun readsPairingCodes() {
        val c = code()
        assertEquals(PC_NAME, c.name)
        assertEquals(7780, c.port)
        assertEquals(Login("a+b/c=&d", "AQEB"), c.shared)
        assertEquals(listOf(Address("Ethernet", PC_LAN, 1), Address("wg 1", PC_VPN, 2)), c.addresses)
        listOf(
            "", "https://example.com", "hello world", "WIFI:S:x;;", link.replace("v=1", "v=2"), link.replace("v=1", "v=3"), link2.replace("fp=A", "fp="),
            link.replace(
                "7780",
                "0",
            ),
            link.replace(PC_LAN, "a%2Fb").replace(PC_VPN, "c%40d"),
        )
            .forEach { assertNull(it, PairingCode.parse(it)) }
    }

    @Test fun pairsWithALoginOfItsOwn() {
        val c = requireNotNull(PairingCode.parse(link2))
        assertEquals(listOf("x-_y", print, null), listOf(c.code, c.fingerprint, c.shared))
        val (cfg, agent) = c.addTo(config(), Login(Pin.join("t.o", print), "AQEB"))
        assertEquals(AGENT, agent.id)
        assertEquals("https", cfg.services.single().scheme)
        assertEquals("t.o" to print, Pin.split(agent.apiKey))
        assertEquals(mapOf("Authorization" to "Bearer t.o", "Argus-Pin" to print), Agent.auth(agent.apiKey))
        assertEquals(mapOf("Authorization" to "Bearer a.b"), Agent.auth(" a.b "))
        assertEquals(agent, c.before(cfg))
    }

    @Test fun pairingReusesHostAndAgent() {
        val (cfg, paired) = code().addTo(config(), requireNotNull(code().shared))
        assertEquals(AGENT, paired.id)
        assertEquals("AQEB", cfg.services.single().pairing)
        assertEquals(listOf(pc), cfg.hosts)
        val (fresh, added) = code().addTo(Config(emptyList(), emptyList(), emptyList()), requireNotNull(code().shared))
        assertEquals(PC_NAME, fresh.hosts.single().name)
        assertEquals(fresh.hosts.single().id, added.hostId)
        // The secret survives saving, but not an export without secrets.
        assertEquals("AQEB", Config.fromJson(fresh.toJson()).services.single().pairing)
        assertEquals("", Config.fromJson(fresh.toJson(includeSecrets = false)).services.single().pairing)
    }

    @Test fun agentProblemsAndExtras() {
        val hosts = Agent.parse(
            """
            {"hosts":[{"name":"server","source":"ssh","ok":true,"level":"crit",
              "drives":[{"device":"sda","model":"WD Blue","passed":true,"tempC":33,"wearPercent":6},{"device":"sdb","error":"needs administrator rights to read"},{"device":"sdc","passed":true,"wearPercent":93,"level":"warn"}],
              "units":[{"name":"nginx","kind":"systemd","state":"inactive","up":false,"watched":true}]}],
             "problems":[{"key":"server:unit:nginx","host":"server","level":"crit","text":"server nginx is not running (inactive)"},{"key":"service:sonarr","host":"server","level":"crit","text":"Sonarr is down"}]}
            """.trimIndent(),
        )
        val server = hosts.single()
        assertEquals(listOf("server nginx is not running (inactive)"), server.issues)
        assertEquals("33 °C · 6% worn", server.drives[0].facts)
        assertNull(server.drives[1].ok)
        assertEquals(listOf(false, false, true), server.drives.map { it.worn })
        assertFalse(server.units.single().up)
        val rel = Agent.parseReliability(
            """{"hosts":[{"name":"pc","source":"local","windows":[{"name":"7d","polls":5,"successPercent":100}]},
            {"name":"server","source":"ssh","windows":[{"name":"24h","polls":5,"successPercent":90},{"name":"7d","polls":50,"successPercent":99.5}]}]}""",
        )
        assertEquals(mapOf("server" to listOf("ssh" to 99.5)), rel)
    }
}
