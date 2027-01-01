package app.music.data.repository

import app.music.data.ApiTestHarness
import app.music.data.InMemoryKeyValueStorage
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.data.api.MusicApiClient
import app.music.domain.User
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DefaultAuthRepositoryTest {

    @Test
    fun refreshSessionRotatesTokensAndReturnsTrue() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/auth/refresh", request.url.encodedPath)
            assertTrue(request.body.asText().contains("\"refresh_token\":\"old-refresh\""))
            respond(
                content = """{"access_token":"new-access","refresh_token":"new-refresh"}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            assertTrue(repository.refreshSession())
            assertEquals("new-access", storage.accessToken())
            assertEquals("new-refresh", storage.refreshToken())
        } finally {
            harness.close()
        }
    }

    @Test
    fun refreshSessionClearsTokensAndReturnsFalseOnApiFailure() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/auth/refresh", request.url.encodedPath)
            respond(
                content = """{"error":{"code":"INVALID_REFRESH_TOKEN","message":"Expired"}}""",
                status = HttpStatusCode.Unauthorized,
                headers = jsonHeaders(),
            )
        }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            assertFalse(repository.refreshSession())
            assertNull(storage.accessToken())
            assertNull(storage.refreshToken())
            assertFalse(repository.isLoggedIn())
        } finally {
            harness.close()
        }
    }

    @Test
    fun refreshSessionWithoutRefreshTokenClearsSessionWithoutRequest() = runTest {
        val harness = ApiTestHarness { error("No request expected") }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("old-access", "  ")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            assertFalse(repository.refreshSession())
            assertNull(storage.accessToken())
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun logoutClearsSession() {
        val storage = SettingsSessionStore(InMemoryKeyValueStorage())
        storage.saveTokens("access", "refresh")
        storage.saveUser(User("u1", "alex", "user"))
        val repository = DefaultAuthRepository(
            MusicApiClient(
                app.music.data.api.createMusicHttpClient(
                    io.ktor.client.engine.mock.MockEngine { error("No request expected") },
                ),
                storage,
            ),
            storage,
        )

        repository.logout()

        assertFalse(repository.isLoggedIn())
        assertNull(storage.accessToken())
        assertNull(storage.refreshToken())
        assertNull(storage.cachedUser())
    }

    @Test
    fun refreshSessionPreservesTokensOnTransientFailure() = runTest {
        val harness = ApiTestHarness {
            respond(
                content = """{"error":{"code":"INTERNAL_ERROR","message":"temporary"}}""",
                status = HttpStatusCode.ServiceUnavailable,
                headers = jsonHeaders(),
            )
        }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("old-access", "old-refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            assertFalse(repository.refreshSession())
            assertEquals("old-access", storage.accessToken())
            assertEquals("old-refresh", storage.refreshToken())
            assertEquals(2, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun currentUserFallsBackToCachedProfileWhenNetworkIsUnavailable() = runTest {
        val user = User("u1", "alex", "admin", "2026-12-26T10:00:00Z")
        val harness = ApiTestHarness {
            throw IllegalStateException("offline")
        }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("access", "refresh")
            storage.saveUser(user)
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            assertEquals(user, repository.currentUser())
            assertTrue(repository.isLoggedIn())
        } finally {
            harness.close()
        }
    }

    @Test
    fun currentUserWithoutCachedProfileRethrowsNetworkError() = runTest {
        val harness = ApiTestHarness {
            throw IllegalStateException("offline")
        }
        try {
            val storage = SettingsSessionStore(InMemoryKeyValueStorage())
            storage.saveTokens("access", "refresh")
            val repository = DefaultAuthRepository(
                MusicApiClient(harness.httpClient, storage),
                storage,
            )

            val error = assertFailsWith<IllegalStateException> {
                repository.currentUser()
            }

            assertEquals("offline", error.message)
        } finally {
            harness.close()
        }
    }
}
