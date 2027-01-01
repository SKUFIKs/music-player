package app.music.data.api

import app.music.data.ApiTestHarness
import app.music.data.InMemoryKeyValueStorage
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.data.repository.DefaultAuthRepository
import app.music.domain.ApiException
import app.music.domain.AuthenticationExpiredException
import app.music.domain.User
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MusicApiClientTest {

    @Test
    fun loginSavesTokensAndReturnsUser() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/auth/login", request.url.encodedPath)
            respond(
                content = authSessionJson(),
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val repository = DefaultAuthRepository(api, sessionStore)

            val user = repository.login(
                username = "alex",
                password = "secret-password",
                deviceName = "Pixel 8",
            )

            assertEquals(User("user-1", "alex", "user"), user)
            assertEquals("access-1", sessionStore.accessToken())
            assertEquals("refresh-1", sessionStore.refreshToken())
            assertTrue(repository.isLoggedIn())

            val request = harness.requests.single()
            assertNull(request.authorization)
            val body = request.body
            assertTrue(body.contains("\"username\":\"alex\""))
            assertTrue(body.contains("\"password\":\"secret-password\""))
            assertTrue(body.contains("\"device_name\":\"Pixel 8\""))
        } finally {
            harness.close()
        }
    }

    @Test
    fun registerSavesTokensAndSendsInviteCode() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/auth/register", request.url.encodedPath)
            respond(
                content = authSessionJson(
                    userId = "user-2",
                    username = "maria",
                    role = "admin",
                    accessToken = "access-r",
                    refreshToken = "refresh-r",
                ),
                status = HttpStatusCode.Created,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, sessionStore),
                sessionStore,
            )

            val user = repository.register(
                username = "maria",
                password = "pass",
                inviteCode = "INV-123",
                deviceName = "Emulator",
            )

            assertEquals(User("user-2", "maria", "admin"), user)
            assertEquals("access-r", sessionStore.accessToken())
            assertEquals("refresh-r", sessionStore.refreshToken())
            val request = harness.requests.single()
            assertNull(request.authorization)
            val body = request.body
            assertTrue(body.contains("\"invite_code\":\"INV-123\""))
            assertTrue(body.contains("\"device_name\":\"Emulator\""))
        } finally {
            harness.close()
        }
    }

    @Test
    fun loginUnauthorizedIsNotRefreshedAndReturnsApiException() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/auth/login", request.url.encodedPath)
            respond(
                content = errorJson("INVALID_CREDENTIALS", "Invalid username or password"),
                status = HttpStatusCode.Unauthorized,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, sessionStore),
                sessionStore,
            )

            val error = assertFailsWith<ApiException> {
                repository.login("alex", "wrong")
            }

            assertEquals(401, error.statusCode)
            assertEquals("INVALID_CREDENTIALS", error.errorCode)
            assertEquals("Invalid username or password", error.message)
            assertEquals(1, harness.requests.size)
            assertEquals("old-access", sessionStore.accessToken())
            assertEquals("old-refresh", sessionStore.refreshToken())
        } finally {
            harness.close()
        }
    }

    @Test
    fun protected401RefreshesAndRetriesOriginalRequestWithNewBearer() = runTest {
        var refreshCalls = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> {
                    when (request.headers[HttpHeaders.Authorization]) {
                        "Bearer old-access" -> respond(
                            content = errorJson("UNAUTHORIZED", "Unauthorized"),
                            status = HttpStatusCode.Unauthorized,
                            headers = jsonHeaders(),
                        )
                        "Bearer new-access" -> respond(
                            content = userProfileJson(),
                            status = HttpStatusCode.OK,
                            headers = jsonHeaders(),
                        )
                        else -> error("Unexpected Authorization header")
                    }
                }
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    assertNull(request.headers[HttpHeaders.Authorization])
                    assertTrue(request.body.asText().contains("\"refresh_token\":\"old-refresh\""))
                    respond(
                        content = tokenPairJson("new-access", "new-refresh"),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, sessionStore),
                sessionStore,
            )

            val user = repository.currentUser()

            assertEquals("user-1", user.id)
            assertEquals("alex", user.username)
            assertEquals("user", user.role)
            assertEquals("2026-12-26T10:00:00Z", user.createdAt)
            assertEquals("new-access", sessionStore.accessToken())
            assertEquals("new-refresh", sessionStore.refreshToken())
            assertEquals(1, refreshCalls)
            assertEquals(
                listOf("/api/v1/me", "/api/v1/auth/refresh", "/api/v1/me"),
                harness.requests.map { it.path },
            )
            assertEquals(
                listOf("Bearer old-access", null, "Bearer new-access"),
                harness.requests.map { it.authorization },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun failedRefreshClearsSessionAndThrowsAuthenticationExpired() = runTest {
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> respond(
                    content = errorJson("UNAUTHORIZED", "Unauthorized"),
                    status = HttpStatusCode.Unauthorized,
                    headers = jsonHeaders(),
                )
                "/api/v1/auth/refresh" -> respond(
                    content = errorJson("INVALID_REFRESH_TOKEN", "Refresh token is invalid or expired"),
                    status = HttpStatusCode.Unauthorized,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, sessionStore),
                sessionStore,
            )

            assertFailsWith<AuthenticationExpiredException> {
                repository.currentUser()
            }

            assertNull(sessionStore.accessToken())
            assertNull(sessionStore.refreshToken())
            assertFalse(repository.isLoggedIn())
            assertEquals(
                listOf("/api/v1/me", "/api/v1/auth/refresh"),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun unauthorizedWithoutRefreshTokenClearsSessionWithoutRefreshCall() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/me", request.url.encodedPath)
            respond(
                content = errorJson("UNAUTHORIZED", "Unauthorized"),
                status = HttpStatusCode.Unauthorized,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            assertFailsWith<AuthenticationExpiredException> {
                api.me()
            }

            assertNull(sessionStore.accessToken())
            assertNull(sessionStore.refreshToken())
            assertEquals(listOf("/api/v1/me"), harness.requests.map { it.path })
        } finally {
            harness.close()
        }
    }

    @Test
    fun repeated401AfterSuccessfulRefreshClearsSessionWithoutLooping() = runTest {
        var refreshCalls = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> respond(
                    content = errorJson("UNAUTHORIZED", "Unauthorized"),
                    status = HttpStatusCode.Unauthorized,
                    headers = jsonHeaders(),
                )
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    respond(
                        content = tokenPairJson("new-access", "new-refresh"),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            assertFailsWith<AuthenticationExpiredException> {
                api.me()
            }

            assertEquals(1, refreshCalls)
            assertEquals(
                listOf("/api/v1/me", "/api/v1/auth/refresh", "/api/v1/me"),
                harness.requests.map { it.path },
            )
            assertEquals(
                listOf("Bearer old-access", null, "Bearer new-access"),
                harness.requests.map { it.authorization },
            )
            assertNull(sessionStore.accessToken())
            assertNull(sessionStore.refreshToken())
        } finally {
            harness.close()
        }
    }

    @Test
    fun concurrent401PerformsSingleRefresh() = runTest {
        var refreshCalls = 0
        var meCalls = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> {
                    meCalls++
                    when (request.headers[HttpHeaders.Authorization]) {
                        "Bearer old-access" -> respond(
                            content = errorJson("UNAUTHORIZED", "Unauthorized"),
                            status = HttpStatusCode.Unauthorized,
                            headers = jsonHeaders(),
                        )
                        "Bearer new-access" -> respond(
                            content = userProfileJson(),
                            status = HttpStatusCode.OK,
                            headers = jsonHeaders(),
                        )
                        else -> error("Unexpected Authorization header")
                    }
                }
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    delay(50)
                    respond(
                        content = tokenPairJson("new-access", "new-refresh"),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            val first = async { api.me() }
            val second = async { api.me() }
            val firstUser = first.await()
            val secondUser = second.await()

            assertEquals("user-1", firstUser.id)
            assertEquals("user-1", secondUser.id)
            assertEquals(1, refreshCalls)
            assertEquals(4, meCalls)
            assertEquals(
                1,
                harness.requests.count { it.path == "/api/v1/auth/refresh" },
            )
            assertEquals("new-access", sessionStore.accessToken())
            assertEquals("new-refresh", sessionStore.refreshToken())
        } finally {
            harness.close()
        }
    }

    @Test
    fun serverUrlIsReadFromSettingsBeforeEveryRequest() = runTest {
        val harness = ApiTestHarness { request ->
            when (request.url.host) {
                "server-a.example" -> respond(
                    content = authSessionJson(),
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
                "server-b.example" -> respond(
                    content = userProfileJson(),
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected host ${request.url.host}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.setServerUrl("http://server-a.example:18080/")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            api.login("alex", "secret")
            sessionStore.setServerUrl("http://server-b.example:18080/")
            val user = api.me()

            assertEquals("alex", user.username)
            assertEquals(
                listOf("server-a.example", "server-b.example"),
                harness.requests.map { it.host },
            )
            assertEquals(
                listOf("/api/v1/auth/login", "/api/v1/me"),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun createInviteUsesBearerAndMapsResponse() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/invites", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers[HttpHeaders.Authorization])
            assertTrue(request.body.asText().contains("\"expires_in_hours\":72"))
            respond(
                content = """{"code":"INV-ABC123","expires_at":"2026-12-28T12:00:00Z"}""",
                status = HttpStatusCode.Created,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            val invite = api.createInvite(72)

            assertEquals("INV-ABC123", invite.code)
            assertEquals("2026-12-28T12:00:00Z", invite.expiresAt)
        } finally {
            harness.close()
        }
    }

    @Test
    fun healthEndpointsDoNotRequireAuthentication() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertNull(request.headers[HttpHeaders.Authorization])
            when (request.url.encodedPath) {
                "/health/live" -> respond(
                    content = """{"status":"ok"}""",
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
                "/health/ready" -> respond(
                    content = """{"status":"unavailable"}""",
                    status = HttpStatusCode.ServiceUnavailable,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.setServerUrl("http://server.example:18080/")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            assertEquals("ok", api.healthLive().status)
            val error = assertFailsWith<ApiException> { api.healthReady() }
            assertEquals(503, error.statusCode)
            assertEquals(listOf("/health/live", "/health/ready"), harness.requests.map { it.path })
        } finally {
            harness.close()
        }
    }

    @Test
    fun transientRefresh503IsRetriedAndProtectedRequestSucceeds() = runTest {
        var refreshCalls = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> {
                    when (request.headers[HttpHeaders.Authorization]) {
                        "Bearer old-access" -> respond(
                            content = errorJson("UNAUTHORIZED", "Unauthorized"),
                            status = HttpStatusCode.Unauthorized,
                            headers = jsonHeaders(),
                        )
                        "Bearer new-access" -> respond(
                            content = userProfileJson(),
                            status = HttpStatusCode.OK,
                            headers = jsonHeaders(),
                        )
                        else -> error("Unexpected Authorization header")
                    }
                }
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    if (refreshCalls == 1) {
                        respond(
                            content = errorJson("INTERNAL_ERROR", "temporary"),
                            status = HttpStatusCode.ServiceUnavailable,
                            headers = jsonHeaders(),
                        )
                    } else {
                        respond(
                            content = tokenPairJson("new-access", "new-refresh"),
                            status = HttpStatusCode.OK,
                            headers = jsonHeaders(),
                        )
                    }
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            val user = api.me()

            assertEquals("user-1", user.id)
            assertEquals(2, refreshCalls)
            assertEquals("new-access", sessionStore.accessToken())
            assertEquals("new-refresh", sessionStore.refreshToken())
            assertEquals(
                listOf(
                    "/api/v1/me",
                    "/api/v1/auth/refresh",
                    "/api/v1/auth/refresh",
                    "/api/v1/me",
                ),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun transientRefreshFailurePreservesSessionTokens() = runTest {
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/me" -> respond(
                    content = errorJson("UNAUTHORIZED", "Unauthorized"),
                    status = HttpStatusCode.Unauthorized,
                    headers = jsonHeaders(),
                )
                "/api/v1/auth/refresh" -> respond(
                    content = errorJson("INTERNAL_ERROR", "temporary"),
                    status = HttpStatusCode.ServiceUnavailable,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, sessionStore)

            val error = assertFailsWith<ApiException> { api.me() }

            assertEquals(503, error.statusCode)
            assertEquals("old-access", sessionStore.accessToken())
            assertEquals("old-refresh", sessionStore.refreshToken())
            assertTrue(sessionStore.isLoggedIn())
            assertEquals(
                listOf("/api/v1/me", "/api/v1/auth/refresh", "/api/v1/auth/refresh"),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    private fun authSessionJson(
        userId: String = "user-1",
        username: String = "alex",
        role: String = "user",
        accessToken: String = "access-1",
        refreshToken: String = "refresh-1",
    ): String = """
        {
          "user": {"id":"$userId","username":"$username","role":"$role"},
          "access_token":"$accessToken",
          "refresh_token":"$refreshToken"
        }
    """.trimIndent()

    private fun userProfileJson(): String = """
        {
          "id":"user-1",
          "username":"alex",
          "role":"user",
          "created_at":"2026-12-26T10:00:00Z"
        }
    """.trimIndent()

    private fun tokenPairJson(accessToken: String, refreshToken: String): String = """
        {"access_token":"$accessToken","refresh_token":"$refreshToken"}
    """.trimIndent()

    private fun errorJson(code: String, message: String): String =
        """{"error":{"code":"$code","message":"$message"}}"""
}
