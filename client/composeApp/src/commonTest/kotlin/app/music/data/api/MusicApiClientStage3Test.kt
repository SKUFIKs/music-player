package app.music.data.api

import app.music.data.ApiTestHarness
import app.music.data.InMemoryKeyValueStorage
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.domain.ApiException
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MusicApiClientStage3Test {
    private val json = Json { ignoreUnknownKeys = true }

    private fun storeWithTokens(): SettingsSessionStore =
        SettingsSessionStore(InMemoryKeyValueStorage()).apply {
            saveTokens("access-1", "refresh-1")
        }

    @Test
    fun recommendationWaveSendsLimitBearerAndMapsNullableTrackId() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/recommendations/wave", request.url.encodedPath)
            assertEquals("12", request.url.parameters["limit"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = """
                    {
                      "batch_id":"batch-1",
                      "cold_start":true,
                      "items":[
                        {
                          "recommendation_id":"rec-1",
                          "track_id":"track-1",
                          "artist":"Artist A",
                          "title":"Title A",
                          "duration_sec":180,
                          "cover_url":"https://cover.test/a.jpg",
                          "source_bucket":"graph_discovery",
                          "graph_provider":"yt_related",
                          "sources":[{"provider":"yt_music","external_id":"yt-1"}]
                        },
                        {
                          "recommendation_id":"rec-2",
                          "track_id":null,
                          "artist":"Artist B",
                          "title":"Title B",
                          "duration_sec":200,
                          "cover_url":"",
                          "source_bucket":"cold_start",
                          "graph_provider":"none",
                          "sources":[]
                        }
                      ]
                    }
                """.trimIndent(),
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val wave = api.recommendationWave(limit = 12)

            assertEquals("batch-1", wave.batchId)
            assertTrue(wave.coldStart)
            assertEquals(2, wave.items.size)
            val first = wave.items[0]
            assertEquals("rec-1", first.recommendationId)
            assertEquals("track-1", first.trackId)
            assertEquals("Artist A", first.artist)
            assertEquals("Title A", first.title)
            assertEquals(180, first.durationSec)
            assertEquals("https://cover.test/a.jpg", first.coverUrl)
            assertEquals("graph_discovery", first.sourceBucket)
            assertEquals("yt_related", first.graphProvider)
            assertEquals("yt_music", first.sources.single().provider)
            assertEquals("yt-1", first.sources.single().externalId)
            val second = wave.items[1]
            assertNull(second.trackId)
            assertEquals("cold_start", second.sourceBucket)
            assertEquals("none", second.graphProvider)
            assertTrue(second.sources.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun recommendationWaveSessionUsesWaveNextAndMapsSessionId() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/wave/next", request.url.encodedPath)
            assertEquals("10", request.url.parameters["limit"])
            assertEquals("sess-1", request.url.parameters["session_id"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = """
                    {
                      "batch_id":"batch-2",
                      "session_id":"sess-1",
                      "cold_start":false,
                      "items":[]
                    }
                """.trimIndent(),
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())
            val wave = api.recommendationWave(limit = 10, sessionId = "sess-1")
            assertEquals("sess-1", wave.sessionId)
            assertEquals("batch-2", wave.batchId)
        } finally {
            harness.close()
        }
    }

    @Test
    fun banArtistPostsArtistIdWithBearer() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/dislikes/artist/artist-1", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(content = "", status = HttpStatusCode.NoContent)
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            api.banArtist(" artist-1 ")

            assertEquals(
                listOf("/api/v1/dislikes/artist/artist-1"),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun submitRelatedTracksPostsProviderAndItemsAndMapsAccepted() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/tracks/track-1/related", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            assertEquals("yt_related", body.getValue("provider").jsonPrimitive.content)
            val item = body.getValue("items").jsonArray.single().jsonObject
            assertEquals("yt-2", item.getValue("external_id").jsonPrimitive.content)
            assertEquals("Artist", item.getValue("artist").jsonPrimitive.content)
            assertEquals("Title", item.getValue("title").jsonPrimitive.content)
            assertEquals(210, item.getValue("duration_sec").jsonPrimitive.int)
            assertEquals("https://cover.test/2.jpg", item.getValue("cover_url").jsonPrimitive.content)
            respond(
                content = """{"ingested":1}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())
            val response = api.submitRelatedTracks(
                trackId = "track-1",
                items = listOf(
                    RelatedTrackInputDto(
                        externalId = "yt-2",
                        artist = "Artist",
                        title = "Title",
                        durationSec = 210,
                        coverUrl = "https://cover.test/2.jpg",
                    ),
                ),
            )
            assertEquals(1, response.ingested)
        } finally {
            harness.close()
        }
    }

    @Test
    fun submitRelatedTracksMapsNotFoundError() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/tracks/missing/related", request.url.encodedPath)
            respond(
                content = errorJson("TRACK_NOT_FOUND", "Track not found"),
                status = HttpStatusCode.NotFound,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())
            val error = assertFailsWith<ApiException> {
                api.submitRelatedTracks(
                    trackId = "missing",
                    items = listOf(
                        RelatedTrackInputDto("yt-1", "A", "B", 120),
                    ),
                )
            }
            assertEquals(404, error.statusCode)
            assertEquals("TRACK_NOT_FOUND", error.errorCode)
            assertEquals("Track not found", error.message)
        } finally {
            harness.close()
        }
    }

    @Test
    fun playlistsListCreateAndDetailMapResponses() = runTest {
        var call = 0
        val harness = ApiTestHarness { request ->
            assertEquals("Bearer access-1", request.headers["Authorization"])
            call++
            when (call) {
                1 -> {
                    assertEquals(HttpMethod.Get, request.method)
                    assertEquals("/api/v1/playlists", request.url.encodedPath)
                    respond(
                        content = """
                            {"items":[${playlistJson(id = "pl-1", title = "Road", count = 2)}]}
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                2 -> {
                    assertEquals(HttpMethod.Post, request.method)
                    assertEquals("/api/v1/playlists", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertEquals("Chill", body.getValue("title").jsonPrimitive.content)
                    assertTrue(body.getValue("is_collaborative").jsonPrimitive.boolean)
                    respond(
                        content = playlistJson(
                            id = "pl-2",
                            title = "Chill",
                            count = 0,
                            collaborative = true,
                        ),
                        status = HttpStatusCode.Created,
                        headers = jsonHeaders(),
                    )
                }
                3 -> {
                    assertEquals(HttpMethod.Get, request.method)
                    assertEquals("/api/v1/playlists/pl-1", request.url.encodedPath)
                    respond(
                        content = """
                            {
                              "id":"pl-1",
                              "owner_id":"owner-1",
                              "owner_username":"alex",
                              "title":"Road",
                              "is_collaborative":false,
                              "track_count":2,
                              "created_at":"2026-12-26T10:00:00Z",
                              "updated_at":"2026-12-26T10:05:00Z",
                              "tracks":[
                                {
                                  "track_id":"track-1",
                                  "artist":"Artist 1",
                                  "title":"Title 1",
                                  "album":"Album 1",
                                  "duration_sec":211,
                                  "cover_url":"https://cover.test/1.jpg",
                                  "position":1,
                                  "added_by":"owner-1",
                                  "added_at":"2026-12-26T10:01:00Z",
                                  "sources":[{"provider":"yt_music","external_id":"yt-1"}]
                                },
                                {
                                  "track_id":"track-2",
                                  "artist":"Artist 2",
                                  "title":"Title 2",
                                  "album":"",
                                  "duration_sec":212,
                                  "cover_url":"",
                                  "position":2,
                                  "added_by":null,
                                  "added_at":"2026-12-26T10:02:00Z",
                                  "sources":[]
                                }
                              ]
                            }
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected call $call")
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val list = api.playlists()
            assertEquals(1, list.items.size)
            assertEquals("pl-1", list.items.single().id)
            assertEquals("owner-1", list.items.single().ownerId)
            assertEquals("alex", list.items.single().ownerUsername)
            assertEquals(2, list.items.single().trackCount)

            val created = api.createPlaylist("Chill", isCollaborative = true)
            assertEquals("pl-2", created.id)
            assertTrue(created.isCollaborative)

            val detail = api.playlist("pl-1")
            assertEquals("Road", detail.title)
            assertEquals(2, detail.tracks.size)
            val first = detail.tracks[0]
            assertEquals("track-1", first.trackId)
            assertEquals("Album 1", first.album)
            assertEquals(1, first.position)
            assertEquals("owner-1", first.addedBy)
            assertEquals("yt_music", first.sources.single().provider)
            val second = detail.tracks[1]
            assertEquals(2, second.position)
            assertNull(second.addedBy)
            assertTrue(second.sources.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun playlistUpdateDeleteAndTrackMutationsMapRequestsAndResponses() = runTest {
        var call = 0
        val harness = ApiTestHarness { request ->
            assertEquals("Bearer access-1", request.headers["Authorization"])
            call++
            when (call) {
                1 -> {
                    assertEquals(HttpMethod.Patch, request.method)
                    assertEquals("/api/v1/playlists/pl-1", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertEquals("Renamed", body.getValue("title").jsonPrimitive.content)
                    assertFalse(body.containsKey("is_collaborative"))
                    respond(
                        content = playlistJson(id = "pl-1", title = "Renamed", count = 0),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                2 -> {
                    assertEquals(HttpMethod.Delete, request.method)
                    assertEquals("/api/v1/playlists/pl-1", request.url.encodedPath)
                    respond(content = "", status = HttpStatusCode.NoContent)
                }
                3 -> {
                    assertEquals(HttpMethod.Post, request.method)
                    assertEquals("/api/v1/playlists/pl-1/tracks", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertEquals("track-1", body.getValue("track_id").jsonPrimitive.content)
                    respond(
                        content = """{"track_id":"track-1","position":3}""",
                        status = HttpStatusCode.Created,
                        headers = jsonHeaders(),
                    )
                }
                4 -> {
                    assertEquals(HttpMethod.Delete, request.method)
                    assertEquals("/api/v1/playlists/pl-1/tracks/track-1", request.url.encodedPath)
                    respond(content = "", status = HttpStatusCode.NoContent)
                }
                else -> error("Unexpected call $call")
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val updated = api.updatePlaylist("pl-1", title = "Renamed", isCollaborative = null)
            assertEquals("Renamed", updated.title)
            api.deletePlaylist("pl-1")
            val added = api.addTrackToPlaylist("pl-1", "track-1")
            assertEquals("track-1", added.trackId)
            assertEquals(3, added.position)
            api.removeTrackFromPlaylist("pl-1", "track-1")
            assertEquals(4, call)
        } finally {
            harness.close()
        }
    }

    @Test
    fun lyricsMapsResponseAndProviderUnavailableError() = runTest {
        var call = 0
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            call++
            when (call) {
                1 -> {
                    assertEquals("/api/v1/tracks/track-1/lyrics", request.url.encodedPath)
                    respond(
                        content = """
                            {
                              "track_id":"track-1",
                              "synced_lyrics":"[00:01.00]Hello",
                              "plain_lyrics":"Hello",
                              "instrumental":false
                            }
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                2 -> {
                    assertEquals("/api/v1/tracks/track-2/lyrics", request.url.encodedPath)
                    respond(
                        content = errorJson(
                            "LYRICS_PROVIDER_UNAVAILABLE",
                            "Lyrics provider is unavailable",
                        ),
                        status = HttpStatusCode.BadGateway,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected call $call")
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val lyrics = api.lyrics("track-1")
            assertEquals("track-1", lyrics.trackId)
            assertEquals("[00:01.00]Hello", lyrics.syncedLyrics)
            assertEquals("Hello", lyrics.plainLyrics)
            assertFalse(lyrics.instrumental)

            val error = assertFailsWith<ApiException> { api.lyrics("track-2") }
            assertEquals(502, error.statusCode)
            assertEquals("LYRICS_PROVIDER_UNAVAILABLE", error.errorCode)
        } finally {
            harness.close()
        }
    }

    @Test
    fun reactionAndEventsIncludeRecommendationIdOnlyWhenPresent() = runTest {
        val bodies = mutableListOf<String>()
        val harness = ApiTestHarness { request ->
            assertEquals("Bearer access-1", request.headers["Authorization"])
            bodies += request.body.asText()
            when (bodies.size) {
                1, 2 -> respond(content = "", status = HttpStatusCode.NoContent)
                3, 4 -> respond(
                    content = """{"ingested":1}""",
                    status = HttpStatusCode.Accepted,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected request")
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            api.setReaction("track-1", -1, "rec-1")
            api.setReaction("track-1", 0)
            api.ingestEvents(
                listOf(
                    ListeningEventDto(
                        trackId = "track-1",
                        eventType = "skip",
                        listenPercent = 10,
                        occurredAt = "2026-12-26T10:00:00Z",
                        recommendationId = "rec-2",
                    ),
                ),
            )
            api.ingestEvents(
                listOf(
                    ListeningEventDto(
                        trackId = "track-2",
                        eventType = "play_complete",
                        listenPercent = 95,
                        occurredAt = "2026-12-26T10:01:00Z",
                    ),
                ),
            )

            val withRec = json.parseToJsonElement(bodies[0]).jsonObject
            assertEquals(-1, withRec.getValue("reaction").jsonPrimitive.int)
            assertEquals("rec-1", withRec.getValue("recommendation_id").jsonPrimitive.content)

            val withoutRec = json.parseToJsonElement(bodies[1]).jsonObject
            assertEquals(0, withoutRec.getValue("reaction").jsonPrimitive.int)
            assertFalse(withoutRec.containsKey("recommendation_id"))

            val eventWithRec = json.parseToJsonElement(bodies[2])
                .jsonObject.getValue("events").jsonArray.single().jsonObject
            assertEquals("rec-2", eventWithRec.getValue("recommendation_id").jsonPrimitive.content)
            val eventWithoutRec = json.parseToJsonElement(bodies[3])
                .jsonObject.getValue("events").jsonArray.single().jsonObject
            assertFalse(eventWithoutRec.containsKey("recommendation_id"))

            val paths = harness.requests.map { it.path }
            assertEquals(
                listOf(
                    "/api/v1/tracks/track-1/reaction",
                    "/api/v1/tracks/track-1/reaction",
                    "/api/v1/events",
                    "/api/v1/events",
                ),
                paths,
            )
            assertEquals(
                listOf(HttpMethod.Put, HttpMethod.Put, HttpMethod.Post, HttpMethod.Post),
                harness.requests.map { it.method },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun newProtectedEndpointRefreshesExpiredTokenAndRetriesOnce() = runTest {
        var waveCalls = 0
        var refreshCalls = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/tracks/track-1/lyrics" -> {
                    waveCalls++
                    when (request.headers["Authorization"]) {
                        "Bearer old-access" -> respond(
                            content = errorJson("UNAUTHORIZED", "Unauthorized"),
                            status = HttpStatusCode.Unauthorized,
                            headers = jsonHeaders(),
                        )
                        "Bearer new-access" -> respond(
                            content = """
                                {
                                  "track_id":"track-1",
                                  "synced_lyrics":"",
                                  "plain_lyrics":"Plain",
                                  "instrumental":true
                                }
                            """.trimIndent(),
                            status = HttpStatusCode.OK,
                            headers = jsonHeaders(),
                        )
                        else -> error("Unexpected Authorization")
                    }
                }
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    respond(
                        content = """{"access_token":"new-access","refresh_token":"new-refresh"}""",
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val store = SettingsSessionStore(InMemoryKeyValueStorage())
            store.saveTokens("old-access", "old-refresh")
            val api = MusicApiClient(harness.httpClient, store)

            val lyrics = api.lyrics("track-1")

            assertTrue(lyrics.instrumental)
            assertEquals("Plain", lyrics.plainLyrics)
            assertEquals(1, refreshCalls)
            assertEquals(2, waveCalls)
            assertEquals(
                listOf(
                    "/api/v1/tracks/track-1/lyrics",
                    "/api/v1/auth/refresh",
                    "/api/v1/tracks/track-1/lyrics",
                ),
                harness.requests.map { it.path },
            )
            assertEquals(
                listOf("Bearer old-access", null, "Bearer new-access"),
                harness.requests.map { it.authorization },
            )
            assertEquals("new-access", store.accessToken())
            assertEquals("new-refresh", store.refreshToken())
        } finally {
            harness.close()
        }
    }

    private fun playlistJson(
        id: String,
        title: String,
        count: Int,
        collaborative: Boolean = false,
    ): String = """
        {
          "id":"$id",
          "owner_id":"owner-1",
          "owner_username":"alex",
          "title":"$title",
          "is_collaborative":$collaborative,
          "track_count":$count,
          "created_at":"2026-12-26T10:00:00Z",
          "updated_at":"2026-12-26T10:05:00Z"
        }
    """.trimIndent()

    private fun errorJson(code: String, message: String): String =
        """{"error":{"code":"$code","message":"$message"}}"""
}
