package app.music.extractor

import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class TrackMatcherTest {
    private fun candidate(
        title: String,
        artist: String,
        duration: Int,
        videoId: String,
    ) = Track(
        artist = artist,
        title = title,
        durationSec = duration,
        sources = listOf(TrackSource(PROVIDER_YT_MUSIC, videoId)),
    )

    @Test
    fun respectsDurationToleranceAndPrefersClosestMatch() {
        val target = Track(artist = "Rick Astley", title = "Never Gonna Give You Up", durationSec = 200)
        val best = selectBestTrackMatch(
            target,
            listOf(
                candidate("Never Gonna Give You Up", "Rick Astley", 221, "far"),
                candidate("Never Gonna Give You Up", "Cover Band", 210, "cover"),
                candidate("Never Gonna Give You Up", "Rick Astley", 213, "right"),
                candidate("Never Gonna Give You Up", "Rick Astley", 195, "closer"),
            ),
        )
        assertEquals("closer", best?.primarySource?.externalId)
    }

    @Test
    fun rejectsCandidatesOutsideTwentySecondWindow() {
        val target = Track(artist = "Artist", title = "Song", durationSec = 200)
        assertNull(
            selectBestTrackMatch(
                target,
                listOf(
                    candidate("Song", "Artist", 179, "short"),
                    candidate("Song", "Artist", 221, "long"),
                ),
            ),
        )
    }

    @Test
    fun matchesCyrillicMetadata() {
        val target = Track(artist = "Валентин Стрыкало", title = "Так грі", durationSec = 279)
        val best = selectBestTrackMatch(
            target,
            listOf(candidate("Так грі", "Валентин Стрикало", 279, "cyrillic-video")),
        )
        assertEquals("cyrillic-video", best?.primarySource?.externalId)
    }

    @Test
    fun matchesFeatWithTitleVariantsByTokenOverlap() {
        val target = Track(
            artist = "Tame Impala",
            title = "Dracula (with JENNIE)",
            durationSec = 209,
        )
        val best = selectBestTrackMatch(
            target,
            listOf(
                candidate("Disciples", "Tame Impala", 210, "other"),
                candidate("Dracula (feat. JENNIE)", "Tame Impala", 210, "dracula"),
                candidate("Dracula (Live)", "Tame Impala", 211, "live"),
            ),
        )
        assertEquals("dracula", best?.primarySource?.externalId)
    }

    @Test
    fun rejectsSimilarTitleWithDifferentArtistAndSuffix() {
        val target = Track(artist = "Craspore", title = "Flashbacks", durationSec = 262)
        assertNull(
            selectBestTrackMatch(
                target,
                listOf(candidate("Flashback", "Cassetter", 262, "wrong-artist")),
            ),
        )
    }

    @Test
    fun matchesRadioEditWordOrder() {
        val target = Track(
            artist = "Feder",
            title = "Blind (feat. Emmi) (Radio Edit)",
            durationSec = 194,
        )
        val best = selectBestTrackMatch(
            target,
            listOf(candidate("Blind [Radio Edit] (feat. Emmi)", "Feder", 194, "feder-video")),
        )
        assertEquals("feder-video", best?.primarySource?.externalId)
    }
}
