package app.music.data.api

import app.music.data.ApiTestHarness
import app.music.data.InMemoryKeyValueStorage
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import java.net.InetAddress
import java.net.ServerSocket
import java.util.Collections
import java.util.Base64
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.coroutines.runBlocking
import okhttp3.Request
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AuthorizedHttpClientTest {

    @Test
    fun addsBearerAndRefreshesTokenOnceOn401() = runBlocking {
        val authHeaders = Collections.synchronizedList(mutableListOf<String?>())
        val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        val serverThread = thread(isDaemon = true) {
            repeat(2) {
                server.accept().use { socket ->
                    val reader = socket.getInputStream().bufferedReader(Charsets.ISO_8859_1)
                    var authorization: String? = null
                    while (true) {
                        val line = reader.readLine() ?: break
                        if (line.isEmpty()) break
                        if (line.startsWith("Authorization:", ignoreCase = true)) {
                            authorization = line.substringAfter(':').trim()
                        }
                    }
                    authHeaders += authorization
                    val output = socket.getOutputStream()
                    val rawResponse = if (authorization == "Bearer old-access") {
                        "HTTP/1.1 401 Unauthorized\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
                    } else {
                        "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"
                    }
                    output.write(rawResponse.toByteArray(Charsets.ISO_8859_1))
                    output.flush()
                }
            }
        }
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/auth/refresh", request.url.encodedPath)
            respond(
                content = """{"access_token":"new-access","refresh_token":"new-refresh"}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.setServerUrl("http://127.0.0.1:${server.localPort}")
            sessionStore.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val authorized = AuthorizedHttpClient(sessionStore, api)

            val response = authorized.client.newCall(
                Request.Builder()
                    .url("http://127.0.0.1:${server.localPort}/media")
                    .build(),
            ).execute()

            response.use {
                assertEquals(200, it.code)
                assertEquals("ok", it.body?.string())
            }
            assertEquals("new-access", sessionStore.accessToken())
            assertEquals("new-refresh", sessionStore.refreshToken())
            assertEquals(
                listOf("Bearer old-access", "Bearer new-access"),
                authHeaders.toList(),
            )
        } finally {
            harness.close()
            server.close()
            serverThread.join(2000)
        }
    }

    @Test
    fun proactivelyRefreshesTokenThatExpiresWithinSkewWindow() = runBlocking {
        val authHeaders = Collections.synchronizedList(mutableListOf<String?>())
        val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        val serverThread = thread(isDaemon = true) {
            server.accept().use { socket ->
                val reader = socket.getInputStream().bufferedReader(Charsets.ISO_8859_1)
                var authorization: String? = null
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) break
                    if (line.startsWith("Authorization:", ignoreCase = true)) {
                        authorization = line.substringAfter(':').trim()
                    }
                }
                authHeaders += authorization
                socket.getOutputStream().apply {
                    write(
                        "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"
                            .toByteArray(Charsets.ISO_8859_1),
                    )
                    flush()
                }
            }
        }
        val refreshCalls = AtomicInteger(0)
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/auth/refresh", request.url.encodedPath)
            refreshCalls.incrementAndGet()
            respond(
                content = """{"access_token":"new-access","refresh_token":"new-refresh"}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.setServerUrl("http://127.0.0.1:${server.localPort}")
            val expiring = jwtWithExpirySeconds(System.currentTimeMillis() / 1000 + 10)
            sessionStore.saveTokens(expiring, "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val authorized = AuthorizedHttpClient(sessionStore, api)

            authorized.client.newCall(
                Request.Builder()
                    .url("http://127.0.0.1:${server.localPort}/media")
                    .header("Range", "bytes=0-1023")
                    .build(),
            ).execute().use { response ->
                assertEquals(200, response.code)
                assertEquals("ok", response.body?.string())
            }

            assertEquals(1, refreshCalls.get())
            assertEquals("new-access", sessionStore.accessToken())
            assertEquals("new-refresh", sessionStore.refreshToken())
            assertEquals(listOf("Bearer new-access"), authHeaders.toList())
        } finally {
            harness.close()
            server.close()
            serverThread.join(2000)
        }
    }

    @Test
    fun doesNotSendBearerTokenOrRefreshToDifferentOrigin() = runBlocking {
        val authHeaders = Collections.synchronizedList(mutableListOf<String?>())
        val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        val serverThread = thread(isDaemon = true) {
            server.accept().use { socket ->
                val reader = socket.getInputStream().bufferedReader(Charsets.ISO_8859_1)
                var authorization: String? = null
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) break
                    if (line.startsWith("Authorization:", ignoreCase = true)) {
                        authorization = line.substringAfter(':').trim()
                    }
                }
                authHeaders += authorization
                socket.getOutputStream().apply {
                    write(
                        "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"
                            .toByteArray(Charsets.ISO_8859_1),
                    )
                    flush()
                }
            }
        }
        val refreshCalls = AtomicInteger(0)
        val harness = ApiTestHarness { _ ->
            refreshCalls.incrementAndGet()
            respond(
                content = """{"access_token":"unexpected","refresh_token":"unexpected"}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            // Same host, but a different port — a different origin.
            sessionStore.setServerUrl("http://127.0.0.1:1")
            sessionStore.saveTokens("access-secret", "refresh-secret")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val authorized = AuthorizedHttpClient(sessionStore, api)

            authorized.client.newCall(
                Request.Builder()
                    .url("http://127.0.0.1:${server.localPort}/external-cover.jpg")
                    .build(),
            ).execute().use { response ->
                assertEquals(200, response.code)
                assertEquals("ok", response.body?.string())
            }

            assertEquals(listOf<String?>(null), authHeaders.toList())
            assertEquals(0, refreshCalls.get())
            assertEquals("access-secret", sessionStore.accessToken())
            assertEquals("refresh-secret", sessionStore.refreshToken())
        } finally {
            harness.close()
            server.close()
            serverThread.join(2000)
        }
    }

    @Test
    fun jwtExpiryDetectionReadsExpClaimAndIgnoresOpaqueTokens() {
        val now = 1_800_000_000_000L
        val expiringSoon = jwtWithExpirySeconds(now / 1000 + 10)
        val stillValid = jwtWithExpirySeconds(now / 1000 + 120)

        assertTrue(isJwtExpiringSoon(expiringSoon, nowMillis = now, skewMillis = 30_000L))
        assertFalse(isJwtExpiringSoon(stillValid, nowMillis = now, skewMillis = 30_000L))
        assertFalse(isJwtExpiringSoon("opaque-token", nowMillis = now, skewMillis = 30_000L))
    }

    private fun jwtWithExpirySeconds(expSeconds: Long): String {
        val encoder = Base64.getUrlEncoder().withoutPadding()
        val header = encoder.encodeToString("""{"alg":"HS256","typ":"JWT"}""".toByteArray())
        val payload = encoder.encodeToString("""{"exp":$expSeconds}""".toByteArray())
        return "$header.$payload.signature"
    }
}
