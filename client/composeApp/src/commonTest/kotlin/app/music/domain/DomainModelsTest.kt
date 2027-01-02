package app.music.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DomainModelsTest {
    @Test
    fun proxyConfigValidatesPerType() {
        assertNull(ProxyConfig().validationError())
        assertNull(ProxyConfig().validationError())

        assertEquals(
            "Укажите хост прокси",
            ProxyConfig(type = ProxyType.HTTP, host = " ", port = 8080).validationError(),
        )
        assertEquals(
            "Порт прокси должен быть от 1 до 65535",
            ProxyConfig(type = ProxyType.SOCKS5, host = "127.0.0.1", port = 0).validationError(),
        )
        assertNull(
            ProxyConfig(
                type = ProxyType.SOCKS5,
                host = "127.0.0.1",
                port = 1080,
                username = "user",
                password = "pass",
            ).validationError(),
        )
    }

    @Test
    fun trackPrefersYouTubeMusicSource() {
        val track = Track(
            artist = "Artist",
            title = "Title",
            sources = listOf(
                TrackSource(PROVIDER_SOUNDCLOUD, "sc-1"),
                TrackSource(PROVIDER_YT_MUSIC, "yt-1"),
            ),
        )

        assertEquals(TrackSource(PROVIDER_YT_MUSIC, "yt-1"), track.primarySource)
        assertEquals("yt_music:yt-1", track.playbackKey)
    }

    @Test
    fun trackFallbacksToFirstSourceAndStableMetadataKey() {
        val withSource = Track(
            artist = "A",
            title = "B",
            sources = listOf(TrackSource(PROVIDER_SOUNDCLOUD, "123")),
        )
        assertEquals(PROVIDER_SOUNDCLOUD, withSource.primarySource?.provider)
        assertEquals("soundcloud:123", withSource.playbackKey)

        val metadataOnly = Track(artist = "A", title = "B")
        assertNull(metadataOnly.primarySource)
        assertEquals("track:A:B", metadataOnly.playbackKey)
    }

    @Test
    fun trackReportsUsableYouTubeSourceOnlyWithNonBlankExternalId() {
        val externalOnly = Track(
            artist = "A",
            title = "B",
            sources = listOf(TrackSource(PROVIDER_SOUNDCLOUD, "sc-1")),
        )
        val blankYouTubeId = externalOnly.copy(
            sources = listOf(
                TrackSource(PROVIDER_YT_MUSIC, "   "),
                TrackSource(PROVIDER_SOUNDCLOUD, "sc-1"),
            ),
        )
        val usable = blankYouTubeId.copy(
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "yt-1")),
        )

        assertFalse(externalOnly.hasUsableYouTubeSource)
        assertFalse(blankYouTubeId.hasUsableYouTubeSource)
        assertTrue(usable.hasUsableYouTubeSource)
    }

    @Test
    fun playbackStateCalculatesNavigationAndPlayFlag() {
        val queue = listOf(
            Track(artist = "A", title = "One"),
            Track(artist = "A", title = "Two"),
        )

        val idle = PlaybackState()
        assertFalse(idle.isPlaying)
        assertFalse(idle.hasPrevious)
        assertFalse(idle.hasNext)

        val playingMiddle = PlaybackState(
            currentTrack = queue[0],
            queue = queue,
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )
        assertTrue(playingMiddle.isPlaying)
        assertFalse(playingMiddle.hasPrevious)
        assertTrue(playingMiddle.hasNext)

        val last = playingMiddle.copy(currentIndex = 1, status = PlaybackStatus.PAUSED)
        assertTrue(last.hasPrevious)
        assertFalse(last.hasNext)
        assertFalse(last.isPlaying)
    }

    @Test
    fun eventTypesAreValidatedSet() {
        assertEquals(6, EventTypes.all.size)
        assertTrue(EventTypes.PLAY_COMPLETE in EventTypes.all)
        assertTrue(EventTypes.SKIP in EventTypes.all)
        assertTrue(EventTypes.SOFT_SKIP in EventTypes.all)
        assertTrue(EventTypes.REPEAT in EventTypes.all)
    }

    @Test
    fun downloadKeysPreferCanonicalIdAndAliasesResolveSourceKeys() {
        val canonical = Track(
            id = "track-1",
            artist = "Artist",
            title = "Song",
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-1")),
        )
        val searchResult = canonical.copy(id = null)

        assertEquals("id:track-1", canonical.downloadKey)
        assertEquals("source:yt_music:video-1", canonical.downloadSourceKey)
        assertEquals("source:yt_music:video-1", searchResult.downloadKey)

        val downloaded = TrackDownload(
            trackKey = "id:track-1",
            status = TrackDownloadStatus.DOWNLOADED,
            bytesDownloaded = 100,
            totalBytes = 100,
        )
        val state = DownloadsState(
            tracks = mapOf("id:track-1" to downloaded),
            aliases = mapOf("source:yt_music:video-1" to "id:track-1"),
        )
        assertEquals(downloaded, state.downloadFor(canonical))
        assertEquals(downloaded, state.downloadFor(searchResult))
        assertEquals(1f, downloaded.progress)
    }
}
