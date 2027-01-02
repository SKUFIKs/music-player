package app.music.data.repository

import app.music.data.ApiTestHarness
import app.music.data.FakeEventQueue
import app.music.data.FakeLikedTracksCache
import app.music.data.InMemoryKeyValueStorage
import app.music.data.api.MusicApiClient
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.InMemoryTrackBlacklist
import app.music.data.local.SettingsSessionStore
import app.music.data.local.TrackBlacklist
import app.music.data.sync.EventSyncManager
import app.music.domain.ApiException
import app.music.domain.ListeningEvent
import app.music.domain.PROVIDER_SOUNDCLOUD
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Track
import app.music.domain.TrackSource
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class DefaultMusicRepositoryTest {

    private val json = Json { ignoreUnknownKeys = true }

    private fun TestScope.createRepository(
        api: MusicApiClient,
        cache: FakeLikedTracksCache = FakeLikedTracksCache(),
        queue: FakeEventQueue = FakeEventQueue(),
        databaseDispatcher: CoroutineDispatcher = UnconfinedTestDispatcher(testScheduler),
        blacklist: TrackBlacklist = InMemoryTrackBlacklist(),
    ): Triple<DefaultMusicRepository, FakeLikedTracksCache, FakeEventQueue> {
        val manager = EventSyncManager(
            api = api,
            eventQueue = queue,
            scope = backgroundScope,
            databaseDispatcher = databaseDispatcher,
        )
        return Triple(
            DefaultMusicRepository(
                api = api,
                likedTracksCache = cache,
                eventQueue = queue,
                eventSyncManager = manager,
                databaseDispatcher = databaseDispatcher,
                trackBlacklist = blacklist,
            ),
            cache,
            queue,
        )
    }

    @Test
    fun likedTracksMapsTrackIdsSourcesPaginationAndReplacesCache() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/library/likes", request.url.encodedPath)
            assertEquals("25", request.url.parameters["limit"])
            assertEquals("50", request.url.parameters["offset"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = """
                    {
                      "items": [
                        {
                          "track_id": "track-1",
                          "artist": "Rick Astley",
                          "title": "Never Gonna Give You Up",
                          "album": "Whenever You Need Somebody",
                          "duration_sec": 213,
                          "cover_url": "https://cdn.example.com/rick.jpg",
                          "liked_at": "2026-12-26T10:05:00Z",
                          "sources": [
                            {"provider": "yt_music", "external_id": "dQw4w9WgXcQ"},
                            {"provider": "soundcloud", "external_id": "sc-1"}
                          ]
                        }
                      ],
                      "total": 7,
                      "limit": 25,
                      "offset": 50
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
            val initialCache = listOf(Track(id = "old", artist = "Old", title = "Old"))
            val cache = FakeLikedTracksCache(initialCache)
            val (repository, _, _) = createRepository(api, cache)

            val page = repository.likedTracks(limit = 25, offset = 50)

            assertEquals(7, page.total)
            assertEquals(25, page.limit)
            assertEquals(50, page.offset)
            val track = page.items.single()
            assertEquals("track-1", track.id)
            assertEquals("Rick Astley", track.artist)
            assertEquals("Never Gonna Give You Up", track.title)
            assertEquals("Whenever You Need Somebody", track.album)
            assertEquals(213, track.durationSec)
            assertEquals("https://cdn.example.com/rick.jpg", track.coverUrl)
            assertEquals("2026-12-26T10:05:00Z", track.likedAt)
            assertEquals(
                listOf(
                    TrackSource(PROVIDER_YT_MUSIC, "dQw4w9WgXcQ"),
                    TrackSource(PROVIDER_SOUNDCLOUD, "sc-1"),
                ),
                track.sources,
            )
            assertEquals(0, cache.replaceCalls)
            assertEquals(1, cache.upsertCalls)
            assertEquals(initialCache + page.items, cache.stored)
        } finally {
            harness.close()
        }
    }

    @Test
    fun allLikedTracksLoadsEveryPageAndReplacesCache() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/library/likes", request.url.encodedPath)
            assertEquals("100", request.url.parameters["limit"])
            val offset = request.url.parameters["offset"]
            when (offset) {
                "0" -> respond(
                    content = """
                        {
                          "items": [
                            {
                              "track_id": "track-1",
                              "artist": "Artist 1",
                              "title": "One",
                              "album": "Album",
                              "duration_sec": 180,
                              "cover_url": "",
                              "liked_at": "2026-12-26T10:05:00Z",
                              "sources": [{"provider": "yt_music", "external_id": "video-1"}]
                            },
                            {
                              "track_id": "track-2",
                              "artist": "Artist 2",
                              "title": "Two",
                              "album": "Album",
                              "duration_sec": 200,
                              "cover_url": "",
                              "liked_at": "2026-12-26T10:04:00Z",
                              "sources": [{"provider": "yt_music", "external_id": "video-2"}]
                            }
                          ],
                          "total": 3,
                          "limit": 100,
                          "offset": 0
                        }
                    """.trimIndent(),
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )

                "2" -> respond(
                    content = """
                        {
                          "items": [
                            {
                              "track_id": "track-3",
                              "artist": "Artist 3",
                              "title": "Three",
                              "album": "Album",
                              "duration_sec": 210,
                              "cover_url": "",
                              "liked_at": "2026-12-26T10:03:00Z",
                              "sources": [{"provider": "yt_music", "external_id": "video-3"}]
                            }
                          ],
                          "total": 3,
                          "limit": 100,
                          "offset": 2
                        }
                    """.trimIndent(),
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )

                else -> error("unexpected offset: $offset")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val cache = FakeLikedTracksCache(
                listOf(Track(id = "stale", artist = "Old", title = "Old")),
            )
            val (repository, _, _) = createRepository(api, cache)

            val tracks = repository.allLikedTracks()

            assertEquals(listOf("track-1", "track-2", "track-3"), tracks.map { it.id })
            assertEquals(2, harness.requests.size)
            assertEquals(1, cache.replaceCalls)
            assertEquals(0, cache.upsertCalls)
            assertEquals(tracks, cache.stored)
        } finally {
            harness.close()
        }
    }

    @Test
    fun likedTracksApiErrorThrowsApiExceptionAndKeepsCache() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/library/likes", request.url.encodedPath)
            assertEquals("500", request.url.parameters["limit"])
            respond(
                content = """{"error":{"code":"VALIDATION_ERROR","message":"limit must be between 1 and 100"}}""",
                status = HttpStatusCode.BadRequest,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val existing = listOf(Track(id = "cached-1", artist = "A", title = "B"))
            val cache = FakeLikedTracksCache(existing)
            val (repository, _, _) = createRepository(api, cache)

            val error = assertFailsWith<ApiException> {
                repository.likedTracks(limit = 500, offset = 0)
            }

            assertEquals(400, error.statusCode)
            assertEquals("VALIDATION_ERROR", error.errorCode)
            assertEquals("limit must be between 1 and 100", error.message)
            assertEquals(0, cache.replaceCalls)
            assertEquals(existing, cache.stored)
        } finally {
            harness.close()
        }
    }

    @Test
    fun cachedLikedTracksReturnsLocalSnapshotWithoutNetwork() = runTest {
        val harness = ApiTestHarness { error("No network call expected") }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val cached = listOf(
                Track(id = "cached-1", artist = "A", title = "One", likedAt = "2026-12-26T10:00:00Z"),
                Track(id = "cached-2", artist = "B", title = "Two", likedAt = "2026-12-25T10:00:00Z"),
            )
            val cache = FakeLikedTracksCache(cached)
            val (repository, _, _) = createRepository(api, cache)

            val page = repository.cachedLikedTracks()

            assertEquals(cached, page.items)
            assertEquals(2, page.total)
            assertEquals(0, page.offset)
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun resolveAndSyncPrefersYouTubeMusicSourceAndMapsResponse() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/tracks/resolve-sync", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            assertEquals("yt_music", body.getValue("provider").jsonPrimitive.content)
            assertEquals("yt-1", body.getValue("external_id").jsonPrimitive.content)
            assertEquals("Artist", body.getValue("artist").jsonPrimitive.content)
            assertEquals("Title", body.getValue("title").jsonPrimitive.content)
            assertEquals("Album", body.getValue("album").jsonPrimitive.content)
            assertEquals(213, body.getValue("duration_sec").jsonPrimitive.int)
            assertEquals("https://cover.test/a.jpg", body.getValue("cover_url").jsonPrimitive.content)
            respond(
                content = """{"track_id":"canonical-1","created":true}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val (repository, _, _) = createRepository(api)
            val soundcloud = TrackSource(PROVIDER_SOUNDCLOUD, "sc-1")
            val ytMusic = TrackSource(PROVIDER_YT_MUSIC, "yt-1")
            val track = Track(
                artist = "Artist",
                title = "Title",
                album = "Album",
                durationSec = 213,
                coverUrl = "https://cover.test/a.jpg",
                sources = listOf(soundcloud, ytMusic),
            )

            val resolved = repository.resolveAndSync(track)

            assertEquals("canonical-1", resolved.id)
            assertEquals(listOf(ytMusic), resolved.sources)
            assertEquals(track.artist, resolved.artist)
            assertEquals(track.title, resolved.title)
            assertEquals(track.durationSec, resolved.durationSec)
        } finally {
            harness.close()
        }
    }

    @Test
    fun resolveAndSyncFallsBackToFirstSourceWhenYouTubeMusicIsAbsent() = runTest {
        val harness = ApiTestHarness { request ->
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            assertEquals("soundcloud", body.getValue("provider").jsonPrimitive.content)
            assertEquals("sc-9", body.getValue("external_id").jsonPrimitive.content)
            respond(
                content = """{"track_id":"canonical-sc","created":false}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val (repository, _, _) = createRepository(api)
            val source = TrackSource(PROVIDER_SOUNDCLOUD, "sc-9")
            val track = Track(artist = "A", title = "B", sources = listOf(source))

            val resolved = repository.resolveAndSync(track)

            assertEquals("canonical-sc", resolved.id)
            assertEquals(listOf(source), resolved.sources)
        } finally {
            harness.close()
        }
    }

    @Test
    fun resolveAndSyncWithoutSourcesThrowsApiExceptionAndMakesNoRequest() = runTest {
        val harness = ApiTestHarness { error("No request expected") }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val (repository, _, _) = createRepository(api)
            val track = Track(artist = "A", title = "B")

            val error = assertFailsWith<ApiException> {
                repository.resolveAndSync(track)
            }

            assertEquals(400, error.statusCode)
            assertEquals("VALIDATION_ERROR", error.errorCode)
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun setReactionValidatesSendsPutAndRemovesFromCacheForZeroOrDislike() = runTest {
        val reactions = mutableListOf<Int>()
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Put, request.method)
            assertEquals("/api/v1/tracks/track-1/reaction", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            reactions += body.getValue("reaction").jsonPrimitive.int
            respond(
                content = "",
                status = HttpStatusCode.NoContent,
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val cached = Track(id = "track-1", artist = "A", title = "B", likedAt = "2026-12-26T10:00:00Z")
            val cache = FakeLikedTracksCache(listOf(cached))
            val (repository, _, _) = createRepository(api, cache)

            repository.setReaction("track-1", 1)
            assertTrue(cache.deletedIds.isEmpty())
            assertEquals(listOf(cached), cache.stored)

            repository.setReaction("track-1", 0)
            assertEquals(listOf("track-1"), cache.deletedIds)
            assertTrue(cache.stored.isEmpty())

            repository.setReaction("track-1", -1)
            assertEquals(listOf("track-1", "track-1"), cache.deletedIds)

            assertEquals(listOf(1, 0, -1), reactions)
            assertEquals(3, harness.requests.size)

            val error = assertFailsWith<ApiException> {
                repository.setReaction("track-1", 2)
            }
            assertEquals(400, error.statusCode)
            assertEquals("VALIDATION_ERROR", error.errorCode)
            assertEquals(3, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun setReactionApiErrorDoesNotRemoveCachedTrack() = runTest {
        val harness = ApiTestHarness { request ->
            respond(
                content = """{"error":{"code":"TRACK_NOT_FOUND","message":"Track not found"}}""",
                status = HttpStatusCode.NotFound,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val cached = Track(id = "track-1", artist = "A", title = "B")
            val cache = FakeLikedTracksCache(listOf(cached))
            val (repository, _, _) = createRepository(api, cache)

            val error = assertFailsWith<ApiException> {
                repository.setReaction("track-1", 0)
            }

            assertEquals(404, error.statusCode)
            assertEquals("TRACK_NOT_FOUND", error.errorCode)
            assertEquals(listOf(cached), cache.stored)
            assertTrue(cache.deletedIds.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun enqueueEventPersistsToQueueAndFlushSendsThroughSyncManager() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/events", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            val events = body.getValue("events").jsonArray
            assertEquals(1, events.size)
            val event = events.single().jsonObject
            assertEquals("track-1", event.getValue("track_id").jsonPrimitive.content)
            assertEquals("play_complete", event.getValue("event_type").jsonPrimitive.content)
            assertEquals(95, event.getValue("listen_percent").jsonPrimitive.int)
            assertEquals("2026-12-26T10:00:00Z", event.getValue("occurred_at").jsonPrimitive.content)
            respond(
                content = """{"ingested":1}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val queue = FakeEventQueue()
            val (repository, _, _) = createRepository(api, queue = queue)

            repository.enqueueEvent(
                ListeningEvent(
                    trackId = "track-1",
                    eventType = "play_complete",
                    listenPercent = 95,
                    occurredAt = "2026-12-26T10:00:00Z",
                ),
            )
            assertEquals(1, queue.count())
            assertEquals(1, queue.enqueueCalls)

            val flushed = repository.flushPendingEvents()

            assertEquals(1, flushed)
            assertEquals(0, queue.count())
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun cacheAndQueueAccessDispatchToInjectedDatabaseDispatcher() = runTest {
        val dispatcher = CountingDispatcher()
        val harness = ApiTestHarness { error("No network request expected") }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val (repository, _, _) = createRepository(
                api = api,
                databaseDispatcher = dispatcher,
            )

            repository.enqueueEvent(
                ListeningEvent(
                    trackId = "track-1",
                    eventType = "play_complete",
                    listenPercent = 95,
                    occurredAt = "2026-12-26T10:00:00Z",
                ),
            )
            repository.cachedLikedTracks()

            assertTrue(
                dispatcher.dispatchCount >= 2,
                "queue and cache operations must leave the caller's (Main) dispatcher",
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun recordDislikeAndBanArtistPopulateLocalBlacklist() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/dislikes/artist/artist-1", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(content = "", status = HttpStatusCode.NoContent)
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val blacklist = InMemoryTrackBlacklist()
            val (repository, _, _) = createRepository(api, blacklist = blacklist)
            val disliked = Track(
                id = "track-1",
                artist = "Artist Name",
                title = "Song (Official Audio)",
            )

            repository.recordDislike(disliked)

            assertTrue(
                repository.isTrackBlocked(
                    Track(
                        id = null,
                        artist = "Artist Name",
                        title = "Song [Radio Edit] (feat. Someone)",
                    ),
                ),
            )
            assertTrue(
                blacklist.isBlocked(
                    trackId = "track-1",
                    songKey = app.music.domain.normalizeSongKey(
                        "Artist Name",
                        "Song (Official Audio)",
                    ),
                ),
            )
            assertFalse(blacklist.isBlocked(artistId = "artist name"))
            assertFalse(repository.isTrackBlocked(Track(artist = "Artist Name", title = "Other Song")))

            repository.banArtist("artist-1")

            assertTrue(repository.isTrackBlocked(Track(artist = "Artist 1", title = "Other")))
            assertEquals(1, harness.requests.size)

            val blankError = assertFailsWith<ApiException> {
                repository.banArtist("   ")
            }
            assertEquals(400, blankError.statusCode)
            assertEquals("VALIDATION_ERROR", blankError.errorCode)
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun resolveAndSyncRejectsTrackBlockedAfterCanonicalIdMatch() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/tracks/resolve-sync", request.url.encodedPath)
            respond(
                content = """{"track_id":"canonical-1","created":false}""",
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val blacklist = InMemoryTrackBlacklist(trackIds = listOf("canonical-1"))
            val (repository, _, _) = createRepository(api, blacklist = blacklist)
            val track = Track(
                id = null,
                artist = "Artist",
                title = "Title",
                durationSec = 200,
                sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "yt-1")),
            )

            val error = assertFailsWith<ApiException> {
                repository.resolveAndSync(track)
            }

            assertEquals(403, error.statusCode)
            assertEquals("TRACK_BLOCKED", error.errorCode)
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun recommendationWaveFlushesBeforeRequestAndFiltersBlockedTracks() = runTest {
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/events" -> {
                    assertEquals(HttpMethod.Post, request.method)
                    respond(
                        content = """{"ingested":1}""",
                        status = HttpStatusCode.Accepted,
                        headers = jsonHeaders(),
                    )
                }
                "/api/v1/wave/next" -> {
                    assertEquals(HttpMethod.Get, request.method)
                    assertEquals("sess-1", request.url.parameters["session_id"])
                    respond(
                        content = """
                            {
                              "batch_id":"batch-1",
                              "session_id":"sess-1",
                              "cold_start":false,
                              "items":[
                                {
                                  "recommendation_id":"rec-blocked",
                                  "track_id":"blocked-track",
                                  "artist":"Blocked",
                                  "title":"Blocked Song",
                                  "duration_sec":180,
                                  "source_bucket":"familiar",
                                  "graph_provider":"deezer"
                                },
                                {
                                  "recommendation_id":"rec-ok",
                                  "track_id":"ok-track",
                                  "artist":"Allowed",
                                  "title":"Allowed Song",
                                  "duration_sec":200,
                                  "source_bucket":"familiar",
                                  "graph_provider":"deezer"
                                }
                              ]
                            }
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = SettingsSessionStore(InMemoryKeyValueStorage())
            sessionStore.saveTokens("access-1", "refresh-1")
            val api = MusicApiClient(harness.httpClient, sessionStore)
            val queue = FakeEventQueue()
            val blacklist = InMemoryTrackBlacklist(trackIds = listOf("blocked-track"))
            val (repository, _, _) = createRepository(
                api = api,
                queue = queue,
                blacklist = blacklist,
            )
            repository.enqueueEvent(
                ListeningEvent(
                    trackId = "track-1",
                    eventType = "soft_skip",
                    listenPercent = 45,
                    occurredAt = "2026-12-26T10:00:00Z",
                ),
            )

            val wave = repository.recommendationWave(limit = 10, sessionId = "sess-1")

            assertEquals(listOf("ok-track"), wave.items.map { it.track.id })
            assertEquals(0, queue.count())
            assertEquals(
                listOf("/api/v1/events", "/api/v1/wave/next"),
                harness.requests.map { it.path },
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun recommendationWaveStillLoadsWhenFlushFails() = runTest {
        var eventAttempts = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/events" -> {
                    eventAttempts++
                    respond(
                        content = """{"error":{"code":"INTERNAL_ERROR","message":"boom"}}""",
                        status = HttpStatusCode.InternalServerError,
                        headers = jsonHeaders(),
                    )
                }
                "/api/v1/wave/next" -> respond(
                    content = """
                        {
                          "batch_id":"batch-1",
                          "session_id":"sess-1",
                          "cold_start":false,
                          "items":[{
                            "recommendation_id":"rec-1",
                            "track_id":"track-1",
                            "artist":"Artist",
                            "title":"Title",
                            "duration_sec":180,
                            "source_bucket":"familiar",
                            "graph_provider":"deezer"
                          }]
                        }
                    """.trimIndent(),
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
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
                retryAttempts = 1,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )
            val repository = DefaultMusicRepository(
                api = api,
                likedTracksCache = FakeLikedTracksCache(),
                eventQueue = queue,
                eventSyncManager = manager,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                trackBlacklist = InMemoryTrackBlacklist(),
            )
            repository.enqueueEvent(
                ListeningEvent(
                    trackId = "track-old",
                    eventType = "skip",
                    listenPercent = 5,
                    occurredAt = "2026-12-26T10:00:00Z",
                ),
            )

            val wave = repository.recommendationWave(limit = 10, sessionId = "sess-1")

            assertEquals(1, wave.items.size)
            assertEquals(1, eventAttempts)
            assertEquals(1, queue.count())
        } finally {
            harness.close()
        }
    }

    private class CountingDispatcher : CoroutineDispatcher() {
        var dispatchCount = 0

        override fun dispatch(context: CoroutineContext, block: Runnable) {
            dispatchCount++
            block.run()
        }
    }
}
