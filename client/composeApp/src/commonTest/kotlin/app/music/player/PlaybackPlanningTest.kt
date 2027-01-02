package app.music.player

import app.music.domain.PROVIDER_SOUNDCLOUD
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PlaybackPlanningTest {
    @Test
    fun planUsesSelectedTrackAloneWhenQueueIsEmpty() {
        val selected = track(id = "one")
        val plan = PlaybackQueuePlanner.plan(selected, emptyList())

        assertEquals(listOf(selected), plan.queue)
        assertEquals(0, plan.currentIndex)
        assertEquals(selected, plan.currentTrack)
    }

    @Test
    fun planFindsSelectedTrackInQueueByIdSourceOrMetadata() {
        val first = track(id = "first", title = "First")
        val second = track(id = "second", title = "Second")
        val queue = listOf(first, second)

        val byId = PlaybackQueuePlanner.plan(track(id = "second", title = "Changed title"), queue)
        assertEquals(1, byId.currentIndex)
        assertEquals("second", byId.currentTrack.id)

        val sourceFirst = track(id = null, title = "A").copy(
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "yt-first")),
        )
        val sourceSecond = track(id = null, title = "B").copy(
            sources = listOf(TrackSource(PROVIDER_SOUNDCLOUD, "sc-second")),
        )
        val bySource = PlaybackQueuePlanner.plan(
            track(id = null, title = "renamed").copy(
                sources = listOf(TrackSource(PROVIDER_SOUNDCLOUD, "sc-second")),
            ),
            listOf(sourceFirst, sourceSecond),
        )
        assertEquals(1, bySource.currentIndex)

        val metadataQueue = listOf(
            Track(artist = "Artist A", title = "Song A"),
            Track(artist = "Artist B", title = "Song B"),
        )
        val byMetadata = PlaybackQueuePlanner.plan(
            Track(artist = "Artist B", title = "Song B"),
            metadataQueue,
        )
        assertEquals(1, byMetadata.currentIndex)
    }

    @Test
    fun planFallsBackToSingleTrackWhenSelectedIsNotInQueue() {
        val queue = listOf(track(id = "first"), track(id = "second"))
        val outsider = track(id = "third", title = "Outsider")

        val plan = PlaybackQueuePlanner.plan(outsider, queue)
        assertEquals(listOf(outsider), plan.queue)
        assertEquals(0, plan.currentIndex)
    }

    @Test
    fun nextIndexHonorsQueueBoundaries() {
        assertNull(PlaybackQueuePlanner.nextIndex(0, 0))
        assertNull(PlaybackQueuePlanner.nextIndex(-1, 2))
        assertNull(PlaybackQueuePlanner.nextIndex(2, 2))
        assertEquals(1, PlaybackQueuePlanner.nextIndex(0, 2))
        assertEquals(2, PlaybackQueuePlanner.nextIndex(1, 3))
        assertNull(PlaybackQueuePlanner.nextIndex(2, 3))
        assertNull(PlaybackQueuePlanner.nextIndex(0, 1))
    }

    @Test
    fun previousIndexHonorsQueueBoundaries() {
        assertNull(PlaybackQueuePlanner.previousIndex(-1))
        assertNull(PlaybackQueuePlanner.previousIndex(0))
        assertEquals(0, PlaybackQueuePlanner.previousIndex(1))
        assertEquals(1, PlaybackQueuePlanner.previousIndex(2))
    }

    @Test
    fun shuffleKeepsEveryItemAndChangesMultiItemOrder() {
        val items = (1..8).map { track(id = "t$it", title = "Track $it") }

        val shuffled = PlaybackQueueShuffler.shuffled(items, Random(7))

        assertEquals(items.toSet(), shuffled.toSet())
        assertEquals(items.size, shuffled.size)
        assertTrue(shuffled != items)
        assertEquals(emptyList(), PlaybackQueueShuffler.shuffled(emptyList<Int>(), Random(7)))
        assertEquals(listOf(1), PlaybackQueueShuffler.shuffled(listOf(1), Random(7)))
    }

    @Test
    fun sameTrackPrefersCanonicalIdWhenBothHaveOne() {
        val first = track(id = "id-a", title = "Same")
        val second = track(id = "id-b", title = "Same")
        assertFalse(PlaybackQueuePlanner.sameTrack(first, second))
        assertTrue(PlaybackQueuePlanner.sameTrack(first, first.copy(title = "Renamed")))
    }

    @Test
    fun sameTrackComparesSourceWhenEitherIdIsMissing() {
        val unsynced = Track(
            id = null,
            artist = "A",
            title = "B",
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-1")),
        )
        val synced = unsynced.copy(id = "canonical-id")
        val differentSource = unsynced.copy(
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-2")),
        )

        assertTrue(PlaybackQueuePlanner.sameTrack(unsynced, synced))
        assertFalse(PlaybackQueuePlanner.sameTrack(unsynced, differentSource))
    }

    @Test
    fun sameTrackFallsBackToArtistAndTitle() {
        val metadataOnly = Track(artist = "Artist", title = "Song")
        assertTrue(PlaybackQueuePlanner.sameTrack(metadataOnly, metadataOnly.copy()))
        assertTrue(
            PlaybackQueuePlanner.sameTrack(
                metadataOnly,
                metadataOnly.copy(id = "resolved-id"),
            ),
        )
        assertFalse(
            PlaybackQueuePlanner.sameTrack(
                metadataOnly,
                metadataOnly.copy(title = "Other"),
            ),
        )
    }

    private fun track(id: String?, title: String = "Song"): Track =
        Track(id = id, artist = "Artist", title = title)
}
