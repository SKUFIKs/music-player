package app.music.player

import app.music.domain.EventTypes
import app.music.domain.ListeningEvent
import app.music.domain.Track
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class TrackEventTrackerStage3Test {

    @Test
    fun recommendationIdIsAttachedToPlayCompleteSkipAndRepeat() {
        val events = mutableListOf<ListeningEvent>()
        val tracker = TrackEventTracker(
            emit = events::add,
            timestamp = { FIXED_TIME },
        )
        val track = Track(
            id = "track-1",
            artist = "Artist",
            title = "Song",
            durationSec = 100,
        )

        tracker.onPlaybackStarted(track, recommendationId = "rec-1")
        tracker.onProgress(80_000)

        assertEquals(EventTypes.PLAY_COMPLETE, events.single().eventType)
        assertEquals("rec-1", events.single().recommendationId)

        tracker.onProgress(100_000)
        tracker.onPlaybackStarted(track, recommendationId = "rec-2")
        assertEquals(EventTypes.REPEAT, events[1].eventType)
        assertEquals("rec-1", events[1].recommendationId)

        val skipEvents = mutableListOf<ListeningEvent>()
        val skipTracker = TrackEventTracker(
            emit = skipEvents::add,
            timestamp = { FIXED_TIME },
        )
        skipTracker.onPlaybackStarted(track, recommendationId = "rec-skip")
        skipTracker.onProgress(5_000)
        skipTracker.onManualSwitch()

        assertEquals(EventTypes.SKIP, skipEvents.single().eventType)
        assertEquals("rec-skip", skipEvents.single().recommendationId)
    }

    @Test
    fun recommendationIdIsCarriedThroughDeferredCompletionAndBlankIsNull() {
        val events = mutableListOf<ListeningEvent>()
        val tracker = TrackEventTracker(
            emit = events::add,
            timestamp = { FIXED_TIME },
        )
        val unsynced = Track(
            id = null,
            artist = "Artist",
            title = "Song",
            durationSec = 100,
        )

        tracker.onPlaybackStarted(unsynced, recommendationId = " rec-1 ")
        tracker.onProgress(80_000)
        tracker.onCanonicalTrackResolved(unsynced.copy(id = "canonical-1"))

        assertEquals("canonical-1", events.single().trackId)
        assertEquals("rec-1", events.single().recommendationId)

        val blankEvents = mutableListOf<ListeningEvent>()
        val blankTracker = TrackEventTracker(
            emit = blankEvents::add,
            timestamp = { FIXED_TIME },
        )
        blankTracker.onPlaybackStarted(track = unsynced.copy(id = "track-2"), recommendationId = "  ")
        blankTracker.onProgress(80_000)

        assertNull(blankEvents.single().recommendationId)
    }

    @Test
    fun softSkipCarriesRecommendationIdAndActualPercent() {
        val events = mutableListOf<ListeningEvent>()
        val tracker = TrackEventTracker(
            emit = events::add,
            timestamp = { FIXED_TIME },
        )
        val track = Track(
            id = "track-soft",
            artist = "Artist",
            title = "Song",
            durationSec = 100,
        )

        tracker.onPlaybackStarted(track, recommendationId = " rec-soft ")
        tracker.onProgress(30_000)
        tracker.onManualSwitch()

        assertEquals(EventTypes.SOFT_SKIP, events.single().eventType)
        assertEquals(30, events.single().listenPercent)
        assertEquals("rec-soft", events.single().recommendationId)
    }

    private companion object {
        const val FIXED_TIME = "2026-12-26T10:00:00Z"
    }
}
