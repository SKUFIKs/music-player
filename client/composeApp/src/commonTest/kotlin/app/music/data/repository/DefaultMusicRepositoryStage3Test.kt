package app.music.data.repository

import app.music.data.ApiTestHarness
import app.music.data.FakeEventQueue
import app.music.data.FakeLikedTracksCache
import app.music.data.InMemoryKeyValueStorage
import app.music.data.api.MusicApiClient
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.data.sync.EventSyncManager
import app.music.domain.ApiException
import app.music.domain.ListeningEvent
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.RelatedTrack
import app.music.domain.Track
import app.music.domain.TrackSource
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class DefaultMusicRepositoryStage3Test {
    private val json = Json { ignoreUnknownKeys = true }

    private fun sessionStore(): SettingsSessionStore =
        SettingsSessionStore(InMemoryKeyValueStorage()).apply {
            saveTokens("access-1", "refresh-1")
        }

    private fun TestScope.repository(
        api: MusicApiClient,
        queue: FakeEventQueue = FakeEventQueue(),
        cache: FakeLikedTracksCache = FakeLikedTracksCache(),
    ): DefaultMusicRepository {
        val manager = EventSyncManager(
            api = api,
            eventQueue = queue,
            scope = backgroundScope,
            databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
        )
        return DefaultMusicRepository(
            api = api,
            likedTracksCache = cache,
            eventQueue = queue,
            eventSyncManager = manager,
            databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
        )
    }

    @Test
    fun recommendationWaveMapsDomainModels() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/recommendations/wave", request.url.encodedPath)
            assertEquals("5", request.url.parameters["limit"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = """
                    {
                      "batch_id":"batch-1",
                      "cold_start":false,
                      "items":[
                        {
                          "recommendation_id":"rec-1",
                          "track_id":"track-1",
                          "artist":"Artist",
                          "title":"Title",
                          "duration_sec":180,
                          "cover_url":"https://cover.test/1.jpg",
                          "source_bucket":"graph_discovery",
                          "graph_provider":"yt_related",
                          "sources":[{"provider":"yt_music","external_id":"yt-1"}]
                        },
                        {
                          "recommendation_id":"rec-2",
                          "track_id":null,
                          "artist":"Artist 2",
                          "title":"Title 2",
                          "duration_sec":200,
                          "cover_url":"",
                          "source_bucket":"exploration",
                          "graph_provider":"deezer",
                          "sources":[{"provider":"deezer","external_id":"dz-2"}]
                        }
                      ]
                    }
                """.trimIndent(),
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, sessionStore())
            val wave = repository(api).recommendationWave(limit = 5)

            assertEquals("batch-1", wave.batchId)
            assertFalse(wave.coldStart)
            assertEquals(2, wave.items.size)
            val first = wave.items[0]
            assertEquals("rec-1", first.recommendationId)
            assertEquals("track-1", first.track.id)
            assertEquals("Artist", first.track.artist)
            assertEquals("Title", first.track.title)
            assertEquals(180, first.track.durationSec)
            assertEquals("https://cover.test/1.jpg", first.track.coverUrl)
            assertEquals(listOf(TrackSource(PROVIDER_YT_MUSIC, "yt-1")), first.track.sources)
            assertEquals("graph_discovery", first.sourceBucket)
            assertEquals("yt_related", first.graphProvider)
            val second = wave.items[1]
            assertNull(second.track.id)
            assertEquals("exploration", second.sourceBucket)
        } finally {
            harness.close()
        }
    }

    @Test
    fun submitRelatedTracksFiltersDeduplicatesCapsAndMapsPayload() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/tracks/track-1/related", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            assertEquals("yt_related", body.getValue("provider").jsonPrimitive.content)
            val items = body.getValue("items").jsonArray
            assertEquals(15, items.size)
            assertEquals("yt-0", items.first().jsonObject.getValue("external_id").jsonPrimitive.content)
            assertEquals("yt-14", items.last().jsonObject.getValue("external_id").jsonPrimitive.content)
            assertEquals(60, items.first().jsonObject.getValue("duration_sec").jsonPrimitive.content.toInt())
            respond(
                content = """{"ingested":15}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, sessionStore())
            val input = mutableListOf(
                RelatedTrack(" yt-0 ", " Artist ", " Title ", 60, " https://cover.test/0.jpg "),
                RelatedTrack("yt-0", "Duplicate", "Duplicate", 100),
                RelatedTrack("yt-60", "Low", "Too short", 59),
                RelatedTrack("yt-601", "High", "Too long", 601),
                RelatedTrack(" ", "Blank", "Id", 100),
                RelatedTrack("yt-blank-artist", " ", "Title", 100),
                RelatedTrack("yt-blank-title", "Artist", "", 100),
            )
            for (index in 1..16) {
                input += RelatedTrack(
                    externalId = "yt-$index",
                    artist = "Artist $index",
                    title = "Title $index",
                    durationSec = 60 + index,
                    coverUrl = "https://cover.test/$index.jpg",
                )
            }

            repository(api).submitRelatedTracks("track-1", input)

            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun submitRelatedTracksSkipsNetworkWhenNothingValidAndRejectsBlankTrackId() = runTest {
        val harness = ApiTestHarness { error("No network request expected") }
        try {
            val api = MusicApiClient(harness.httpClient, sessionStore())
            val repo = repository(api)

            repo.submitRelatedTracks(
                "track-1",
                listOf(
                    RelatedTrack("yt-1", "Artist", "Title", 30),
                    RelatedTrack("yt-2", "", "Title", 120),
                ),
            )
            assertTrue(harness.requests.isEmpty())

            val error = kotlin.test.assertFailsWith<ApiException> {
                repo.submitRelatedTracks("   ", listOf(RelatedTrack("yt-1", "A", "B", 120)))
            }
            assertEquals(400, error.statusCode)
            assertEquals("VALIDATION_ERROR", error.errorCode)
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun playlistsAndLyricsEndpointsMapDomainModels() = runTest {
        var call = 0
        val harness = ApiTestHarness { request ->
            assertEquals("Bearer access-1", request.headers["Authorization"])
            call++
            when (call) {
                1 -> {
                    assertEquals(HttpMethod.Get, request.method)
                    assertEquals("/api/v1/playlists", request.url.encodedPath)
                    respond(
                        content = """{"items":[${playlistJson("pl-1", "Road", 1)}]}""",
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                2 -> {
                    assertEquals(HttpMethod.Post, request.method)
                    assertEquals("/api/v1/playlists", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertEquals("Chill", body.getValue("title").jsonPrimitive.content)
                    assertEquals("false", body.getValue("is_collaborative").jsonPrimitive.content)
                    respond(
                        content = playlistJson("pl-2", "Chill", 0),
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
                              "is_collaborative":true,
                              "track_count":1,
                              "created_at":"2026-12-26T10:00:00Z",
                              "updated_at":"2026-12-26T10:05:00Z",
                              "tracks":[{
                                "track_id":"track-1",
                                "artist":"Artist",
                                "title":"Title",
                                "album":"Album",
                                "duration_sec":180,
                                "cover_url":"https://cover.test/1.jpg",
                                "position":1,
                                "added_by":"owner-1",
                                "added_at":"2026-12-26T10:01:00Z",
                                "sources":[{"provider":"yt_music","external_id":"yt-1"}]
                              }]
                            }
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                4 -> {
                    assertEquals(HttpMethod.Patch, request.method)
                    assertEquals("/api/v1/playlists/pl-1", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertFalse(body.containsKey("title"))
                    assertEquals("true", body.getValue("is_collaborative").jsonPrimitive.content)
                    respond(
                        content = playlistJson("pl-1", "Road", 1, collaborative = true),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                5 -> {
                    assertEquals(HttpMethod.Delete, request.method)
                    assertEquals("/api/v1/playlists/pl-1", request.url.encodedPath)
                    respond(content = "", status = HttpStatusCode.NoContent)
                }
                6 -> {
                    assertEquals(HttpMethod.Post, request.method)
                    assertEquals("/api/v1/playlists/pl-1/tracks", request.url.encodedPath)
                    val body = json.parseToJsonElement(request.body.asText()).jsonObject
                    assertEquals("track-1", body.getValue("track_id").jsonPrimitive.content)
                    respond(
                        content = """{"track_id":"track-1","position":2}""",
                        status = HttpStatusCode.Created,
                        headers = jsonHeaders(),
                    )
                }
                7 -> {
                    assertEquals(HttpMethod.Delete, request.method)
                    assertEquals("/api/v1/playlists/pl-1/tracks/track-1", request.url.encodedPath)
                    respond(content = "", status = HttpStatusCode.NoContent)
                }
                8 -> {
                    assertEquals(HttpMethod.Get, request.method)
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
                else -> error("Unexpected call $call")
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, sessionStore())
            val repo = repository(api)

            val list = repo.playlists()
            assertEquals(1, list.size)
            assertEquals("pl-1", list.single().id)
            assertEquals("owner-1", list.single().ownerId)
            assertEquals("alex", list.single().ownerUsername)
            assertEquals(1, list.single().trackCount)

            val created = repo.createPlaylist("Chill", isCollaborative = false)
            assertEquals("pl-2", created.id)
            assertEquals("Chill", created.title)
            assertTrue(created.tracks.isEmpty())

            val detail = repo.playlist("pl-1")
            assertTrue(detail.isCollaborative)
            val playlistTrack = detail.tracks.single()
            assertEquals(1, playlistTrack.position)
            assertEquals("owner-1", playlistTrack.addedBy)
            assertEquals("2026-12-26T10:01:00Z", playlistTrack.addedAt)
            assertEquals("track-1", playlistTrack.track.id)
            assertEquals("Album", playlistTrack.track.album)
            assertEquals(listOf(TrackSource(PROVIDER_YT_MUSIC, "yt-1")), playlistTrack.track.sources)

            val updated = repo.updatePlaylist("pl-1", isCollaborative = true)
            assertTrue(updated.isCollaborative)
            repo.deletePlaylist("pl-1")
            repo.addTrackToPlaylist("pl-1", "track-1")
            repo.removeTrackFromPlaylist("pl-1", "track-1")

            val lyrics = repo.lyrics("track-1")
            assertEquals("track-1", lyrics.trackId)
            assertEquals("[00:01.00]Hello", lyrics.syncedLyrics)
            assertEquals("Hello", lyrics.plainLyrics)
            assertFalse(lyrics.instrumental)
            assertEquals(8, call)
        } finally {
            harness.close()
        }
    }

    @Test
    fun updatePlaylistWithNoFieldsValidatesLocally() = runTest {
        val harness = ApiTestHarness { error("No request expected") }
        try {
            val repo = repository(MusicApiClient(harness.httpClient, sessionStore()))
            val error = kotlin.test.assertFailsWith<ApiException> {
                repo.updatePlaylist("pl-1")
            }
            assertEquals(400, error.statusCode)
            assertEquals("VALIDATION_ERROR", error.errorCode)
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun setReactionOverloadsSendRecommendationIdAndKeepCacheRules() = runTest {
        var call = 0
        val bodies = mutableListOf<String>()
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Put, request.method)
            assertEquals("/api/v1/tracks/track-1/reaction", request.url.encodedPath)
            bodies += request.body.asText()
            call++
            respond(content = "", status = HttpStatusCode.NoContent)
        }
        try {
            val api = MusicApiClient(harness.httpClient, sessionStore())
            val cached = Track(id = "track-1", artist = "A", title = "B")
            val cache = FakeLikedTracksCache(listOf(cached))
            val repo = repository(api, cache = cache)

            repo.setReaction("track-1", 1)
            assertTrue(cache.deletedIds.isEmpty())

            repo.setReaction("track-1", -1, "rec-1")
            assertEquals(listOf("track-1"), cache.deletedIds)

            repo.setReaction("track-1", 1, "  ")
            assertEquals(3, call)

            val first = json.parseToJsonElement(bodies[0]).jsonObject
            assertEquals("1", first.getValue("reaction").jsonPrimitive.content)
            assertFalse(first.containsKey("recommendation_id"))

            val second = json.parseToJsonElement(bodies[1]).jsonObject
            assertEquals("-1", second.getValue("reaction").jsonPrimitive.content)
            assertEquals("rec-1", second.getValue("recommendation_id").jsonPrimitive.content)

            val third = json.parseToJsonElement(bodies[2]).jsonObject
            assertEquals("1", third.getValue("reaction").jsonPrimitive.content)
            assertFalse(third.containsKey("recommendation_id"))
        } finally {
            harness.close()
        }
    }

    @Test
    fun pendingEventWithRecommendationIdRoundTripsThroughQueueAndSyncPayload() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/events", request.url.encodedPath)
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            assertEquals(2, events.size)
            val withRec = events[0].jsonObject
            assertEquals("rec-9", withRec.getValue("recommendation_id").jsonPrimitive.content)
            val withoutRec = events[1].jsonObject
            assertFalse(withoutRec.containsKey("recommendation_id"))
            respond(
                content = """{"ingested":2}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue()
            val repo = repository(
                api = MusicApiClient(harness.httpClient, sessionStore()),
                queue = queue,
            )

            repo.enqueueEvent(
                ListeningEvent(
                    trackId = "track-1",
                    eventType = "play_complete",
                    listenPercent = 95,
                    occurredAt = "2026-12-26T10:00:00Z",
                    recommendationId = "rec-9",
                ),
            )
            repo.enqueueEvent(
                ListeningEvent(
                    trackId = "track-2",
                    eventType = "skip",
                    listenPercent = 10,
                    occurredAt = "2026-12-26T10:00:05Z",
                ),
            )

            assertEquals("rec-9", queue.remaining().first().recommendationId)
            assertNull(queue.remaining()[1].recommendationId)
            assertEquals(2, repo.flushPendingEvents())
            assertEquals(1, harness.requests.size)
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
}
