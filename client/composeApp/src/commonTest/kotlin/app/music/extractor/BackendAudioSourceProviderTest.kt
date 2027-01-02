package app.music.extractor

import app.music.domain.LibraryPage
import app.music.domain.ListeningEvent
import app.music.domain.MusicRepository
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.ProxyConfig
import app.music.domain.SettingsRepository
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class BackendAudioSourceProviderTest {

    @Test
    fun searchSongsDelegatesTrimmedQueryToBackendRepository() = runTest {
        val repository = FakeMusicRepository(
            searchResults = listOf(
                Track(
                    artist = "Rick Astley",
                    title = "Never Gonna Give You Up",
                    sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "lYBUbBu4W08")),
                ),
            ),
        )
        val provider = provider(repository, "https://music.example/")

        val results = provider.searchSongs("  rick astley  ")

        assertEquals(listOf("rick astley"), repository.searchQueries)
        assertEquals(1, results.size)
        assertEquals("lYBUbBu4W08", results.single().primarySource?.externalId)
    }

    @Test
    fun searchSongsBlankQueryReturnsEmptyWithoutCallingRepository() = runTest {
        val repository = FakeMusicRepository()
        val provider = provider(repository, "https://music.example")

        assertEquals(emptyList(), provider.searchSongs("   "))
        assertEquals(emptyList(), repository.searchQueries)
    }

    @Test
    fun resolveUsesTrackEndpointWhenCanonicalIdExists() = runTest {
        val provider = provider(FakeMusicRepository(), "https://music.example/")
        val track = Track(
            id = "track-uuid",
            artist = "Artist",
            title = "Title",
            durationSec = 200,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-id")),
        )

        val stream = provider.resolveAudioSource(track)

        assertEquals("https://music.example/api/v1/tracks/track-uuid/stream", stream.url)
        assertEquals(track, stream.resolvedTrack)
        assertEquals(listOf(stream.url), stream.playableCandidates.map { it.url })
        assertEquals(200L, stream.durationSec)
    }

    @Test
    fun resolveUsesVideoEndpointWhenOnlyYouTubeSourceExists() = runTest {
        val provider = provider(FakeMusicRepository(), "https://music.example")
        val track = Track(
            artist = "Artist",
            title = "Title",
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "lYBUbBu4W08")),
        )

        val stream = provider.resolveAudioSource(track)

        assertEquals("https://music.example/api/v1/stream/lYBUbBu4W08", stream.url)
    }

    @Test
    fun resolveFailsWhenTrackHasNeitherIdNorYouTubeSource() = runTest {
        val provider = provider(FakeMusicRepository(), "https://music.example")
        val track = Track(
            artist = "Artist",
            title = "Title",
            sources = listOf(TrackSource("soundcloud", "sc-1")),
        )

        assertFailsWith<AudioSourceException> {
            provider.resolveAudioSource(track)
        }
    }

    @Test
    fun resolveSearchesBackendForMetadataOnlyTrackAndUsesBestDurationMatch() = runTest {
        val repository = FakeMusicRepository(
            searchResults = listOf(
                Track(
                    artist = "Tame Impala",
                    title = "Dracula (with JENNIE)",
                    durationSec = 240,
                    sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "far-video-id")),
                ),
                Track(
                    artist = "Tame Impala",
                    title = "Dracula (with JENNIE)",
                    durationSec = 209,
                    sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "best-video-id")),
                ),
            ),
        )
        val provider = provider(repository, "https://music.example")
        val track = Track(
            id = null,
            artist = "Tame Impala",
            title = "Dracula (with JENNIE)",
            durationSec = 200,
            sources = emptyList(),
        )

        val stream = provider.resolveAudioSource(track)

        assertEquals(
            listOf("Tame Impala Dracula (with JENNIE)"),
            repository.searchQueries,
        )
        assertEquals("https://music.example/api/v1/stream/best-video-id", stream.url)
        assertEquals("best-video-id", stream.resolvedTrack?.primarySource?.externalId)
    }

    @Test
    fun resolveRejectsMatchedYouTubeTrackFromLocalBlacklist() = runTest {
        val repository = FakeMusicRepository(
            searchResults = listOf(
                Track(
                    artist = "Tame Impala",
                    title = "Dracula (Official Audio)",
                    durationSec = 209,
                    sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "blocked-video-id")),
                ),
            ),
        ).apply {
            blockedCheck = { candidate ->
                candidate.title.contains("Official Audio")
            }
        }
        val provider = provider(repository, "https://music.example")
        val track = Track(
            id = null,
            artist = "Tame Impala",
            title = "Dracula",
            durationSec = 200,
        )

        assertFailsWith<AudioSourceException> {
            provider.resolveAudioSource(track)
        }
        assertEquals(listOf("Tame Impala Dracula"), repository.searchQueries)
        assertEquals(2, repository.blockedChecks.size)
        assertTrue(repository.blockedChecks.last().title.contains("Official Audio"))
    }

    private fun provider(
        repository: MusicRepository,
        serverUrl: String,
    ): BackendAudioSourceProvider = BackendAudioSourceProvider(
        musicRepository = repository,
        settingsRepository = FakeSettingsRepository(serverUrl),
    )

    private class FakeSettingsRepository(
        private var url: String,
    ) : SettingsRepository {
        override fun serverUrl(): String = url
        override fun setServerUrl(url: String) {
            this.url = url
        }

        override fun proxyConfig(): ProxyConfig = ProxyConfig()
        override fun setProxyConfig(config: ProxyConfig) = Unit
    }

    private class FakeMusicRepository(
        private val searchResults: List<Track> = emptyList(),
    ) : MusicRepository {
        val searchQueries = mutableListOf<String>()
        val blockedChecks = mutableListOf<Track>()
        var blockedCheck: (Track) -> Boolean = { false }

        override suspend fun searchTracks(query: String): List<Track> {
            searchQueries += query
            return searchResults
        }

        override suspend fun resolveAndSync(track: Track): Track = track
        override suspend fun likedTracks(limit: Int, offset: Int): LibraryPage = LibraryPage()
        override suspend fun cachedLikedTracks(): LibraryPage = LibraryPage()
        override suspend fun setReaction(trackId: String, reaction: Int) = Unit
        override suspend fun enqueueEvent(event: ListeningEvent) = Unit
        override suspend fun flushPendingEvents(): Int = 0
        override suspend fun isTrackBlocked(track: Track): Boolean {
            blockedChecks += track
            return blockedCheck(track)
        }
    }
}
