package app.music.data.repository

import app.music.data.ApiTestHarness
import app.music.data.FakeEventQueue
import app.music.data.FakeLikedTracksCache
import app.music.data.InMemoryKeyValueStorage
import app.music.data.api.MusicApiClient
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.data.sync.EventSyncManager
import app.music.domain.PROVIDER_YT_MUSIC
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class SearchTracksTest {

    @Test
    fun searchTracksCallsBackendSearchWithJwtAndMapsVideoSources() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/search", request.url.encodedPath)
            assertEquals("rick astley", request.url.parameters["q"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = """
                    {
                      "items": [
                        {
                          "video_id": "lYBUbBu4W08",
                          "title": "Never Gonna Give You Up",
                          "artist": "Rick Astley",
                          "duration_sec": 214,
                          "cover_url": "https://music.example/api/v1/covers?u=abc"
                        }
                      ]
                    }
                """.trimIndent(),
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val queue = FakeEventQueue()
            val manager = EventSyncManager(
                api = api,
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )
            val repository = DefaultMusicRepository(
                api = api,
                likedTracksCache = FakeLikedTracksCache(),
                eventQueue = queue,
                eventSyncManager = manager,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            val tracks = repository.searchTracks("  rick astley  ")

            val track = tracks.single()
            assertEquals(null, track.id)
            assertEquals("Rick Astley", track.artist)
            assertEquals("Never Gonna Give You Up", track.title)
            assertEquals(214, track.durationSec)
            assertEquals("https://music.example/api/v1/covers?u=abc", track.coverUrl)
            assertEquals(
                listOf(PROVIDER_YT_MUSIC to "lYBUbBu4W08"),
                track.sources.map { it.provider to it.externalId },
            )
            assertTrue(harness.requests.single().authorization!!.startsWith("Bearer "))
        } finally {
            harness.close()
        }
    }
}
