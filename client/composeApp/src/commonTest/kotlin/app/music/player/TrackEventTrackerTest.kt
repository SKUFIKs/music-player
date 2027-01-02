package app.music.player

import app.music.domain.EventTypes
import app.music.domain.ListeningEvent
import app.music.domain.Track
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class TrackEventTrackerTest {
    private val events = mutableListOf<ListeningEvent>()
    private val tracker = TrackEventTracker(
        emit = events::add,
        timestamp = { FIXED_TIME },
    )

    @Test
    fun playCompleteIsEmittedOnceAtSeventyFivePercentWithActualPercent() {
        tracker.onPlaybackStarted(track(id = "track-1", durationSec = 100))

        tracker.onProgress(74_999)
        assertTrue(events.isEmpty())

        tracker.onProgress(75_000)
        assertEquals(
            listOf(ListeningEvent("track-1", EventTypes.PLAY_COMPLETE, 75, FIXED_TIME)),
            events,
        )

        tracker.onProgress(85_000)
        tracker.onProgress(100_000)
        tracker.onEnded()
        assertEquals(1, events.size)
        assertEquals(75, events.single().listenPercent)
    }

    @Test
    fun playCompleteUsesActualPercentAtThresholdAndClampsPercent() {
        tracker.onPlaybackStarted(track(id = "track-2", durationSec = 100), durationMs = 100_000)

        tracker.onProgress(85_123)
        assertEquals(EventTypes.PLAY_COMPLETE, events.single().eventType)
        assertEquals(85, events.single().listenPercent)

        val percentEvents = mutableListOf<ListeningEvent>()
        val percentTracker = TrackEventTracker(
            emit = percentEvents::add,
            timestamp = { FIXED_TIME },
        )
        percentTracker.onPlaybackStarted(track(id = "track-3", durationMs = 100_000))
        percentTracker.onProgress(150_000)
        assertEquals(100, percentEvents.single().listenPercent)
    }

    @Test
    fun playCompleteUsesDurationLearnedLater() {
        tracker.onPlaybackStarted(track(id = "track-late-duration"), durationMs = 0)

        tracker.onProgress(74_000, durationMs = 0)
        assertTrue(events.isEmpty())

        tracker.onProgress(75_000, durationMs = 100_000)
        assertEquals(EventTypes.PLAY_COMPLETE, events.single().eventType)
        assertEquals(75, events.single().listenPercent)
    }

    @Test
    fun endedEmitsPlayCompleteAtMostOnceEvenIfThresholdWasNotReached() {
        tracker.onPlaybackStarted(track(id = "track-end", durationSec = 100))
        tracker.onProgress(50_000)

        tracker.onEnded()
        assertEquals(
            listOf(ListeningEvent("track-end", EventTypes.PLAY_COMPLETE, 100, FIXED_TIME)),
            events,
        )

        tracker.onEnded()
        tracker.onProgress(100_000)
        assertEquals(1, events.size)
    }

    @Test
    fun noEventIsEmittedWithoutCanonicalTrackId() {
        val noId = track(id = null, durationSec = 100)
        tracker.onPlaybackStarted(noId)
        tracker.onProgress(75_000)
        tracker.onManualSwitch()
        tracker.onEnded()
        assertTrue(events.isEmpty())
    }

    @Test
    fun pendingPlayCompleteIsEmittedWhenCanonicalIdArrives() {
        val unsynced = track(id = null, durationSec = 100)
        tracker.onPlaybackStarted(unsynced)
        tracker.onProgress(75_000)
        assertTrue(events.isEmpty())

        tracker.onCanonicalTrackResolved(unsynced.copy(id = "canonical-1"))
        assertEquals(
            listOf(ListeningEvent("canonical-1", EventTypes.PLAY_COMPLETE, 75, FIXED_TIME)),
            events,
        )

        tracker.onProgress(90_000)
        tracker.onCanonicalTrackResolved(unsynced.copy(id = "canonical-1"))
        assertEquals(1, events.size)
    }

    @Test
    fun canonicalIdForAnotherTrackIsIgnored() {
        tracker.onPlaybackStarted(track(id = null, durationSec = 100, title = "Mine"))
        tracker.onProgress(75_000)

        tracker.onCanonicalTrackResolved(
            track(id = "other-id", durationSec = 100, title = "Other"),
        )
        assertTrue(events.isEmpty())
    }

    @Test
    fun skipHonorsInclusiveOneToTwentySecondWindow() {
        assertSkipAt(positionMs = 0, shouldEmit = false)
        assertSkipAt(positionMs = 999, shouldEmit = false)
        assertSkipAt(positionMs = 1_000, shouldEmit = true)
        assertSkipAt(positionMs = 20_000, shouldEmit = true, expectedType = EventTypes.SKIP)
        assertSkipAt(positionMs = 20_001, shouldEmit = true, expectedType = EventTypes.SOFT_SKIP)
    }

    @Test
    fun softSkipCoversAfterTwentySecondsUpToFiftyPercent() {
        assertSkipAt(
            positionMs = 20_001,
            shouldEmit = true,
            expectedType = EventTypes.SOFT_SKIP,
            durationSec = 100,
            expectedPercent = 20,
        )
        assertSkipAt(
            positionMs = 50_000,
            shouldEmit = true,
            expectedType = EventTypes.SOFT_SKIP,
            durationSec = 100,
            expectedPercent = 50,
        )
        assertSkipAt(
            positionMs = 51_000,
            shouldEmit = false,
            durationSec = 100,
        )
    }

    @Test
    fun softSkipIsEmittedForUnknownDurationAfterTwentySeconds() {
        val collected = mutableListOf<ListeningEvent>()
        val localTracker = TrackEventTracker(
            emit = collected::add,
            timestamp = { FIXED_TIME },
        )
        localTracker.onPlaybackStarted(track(id = "soft-no-duration"), durationMs = 0)
        localTracker.onProgress(21_000, durationMs = 0)
        localTracker.onManualSwitch()

        assertEquals(
            listOf(ListeningEvent("soft-no-duration", EventTypes.SOFT_SKIP, 0, FIXED_TIME)),
            collected,
        )
    }

    @Test
    fun skipListenPercentIsActualAndClamped() {
        tracker.onPlaybackStarted(track(id = "skip-percent", durationSec = 60))
        tracker.onProgress(15_000)
        tracker.onManualSwitch()

        assertEquals(
            listOf(ListeningEvent("skip-percent", EventTypes.SKIP, 25, FIXED_TIME)),
            events,
        )
    }

    @Test
    fun skipWithoutKnownDurationStillUsesSecondsAndZeroPercent() {
        tracker.onPlaybackStarted(track(id = "skip-no-duration"), durationMs = 0)
        tracker.onProgress(10_000, durationMs = 0)
        tracker.onManualStop()

        assertEquals(
            listOf(ListeningEvent("skip-no-duration", EventTypes.SKIP, 0, FIXED_TIME)),
            events,
        )
    }

    @Test
    fun pauseAndResumeDoNotResetProgressOrEmitSkipPrematurely() {
        tracker.onPlaybackStarted(track(id = "pause-resume", durationSec = 60))
        tracker.onProgress(10_000)
        assertTrue(events.isEmpty())

        // A pause produces no progress; resuming continues from the recorded position.
        tracker.onProgress(10_000)
        tracker.onProgress(12_000)
        assertTrue(events.isEmpty())

        tracker.onManualSwitch()
        assertEquals(1, events.size)
        assertEquals(EventTypes.SKIP, events.single().eventType)
        assertEquals(20, events.single().listenPercent)
    }

    @Test
    fun completedPlaybackDoesNotEmitSkipOnManualSwitch() {
        tracker.onPlaybackStarted(track(id = "completed-no-skip", durationSec = 20))
        tracker.onProgress(15_000)
        assertEquals(EventTypes.PLAY_COMPLETE, events.single().eventType)

        tracker.onManualSwitch()
        tracker.onManualStop()
        assertEquals(1, events.size)
    }

    @Test
    fun skipIsNotDuplicatedForRepeatedManualActions() {
        tracker.onPlaybackStarted(track(id = "dedupe", durationSec = 60))
        tracker.onProgress(5_000)

        tracker.onManualSwitch()
        tracker.onManualSwitch()
        tracker.onManualStop()

        assertEquals(1, events.size)
        assertEquals(EventTypes.SKIP, events.single().eventType)
    }

    @Test
    fun skipWithoutIdCannotBeRetroactivelyEmittedAfterSwitch() {
        val unsynced = track(id = null, durationSec = 60)
        tracker.onPlaybackStarted(unsynced)
        tracker.onProgress(5_000)
        tracker.onManualSwitch()
        assertTrue(events.isEmpty())

        tracker.onCanonicalTrackResolved(unsynced.copy(id = "late-id"))
        assertTrue(events.isEmpty())
    }

    @Test
    fun repeatIsEmittedAfterEndedAndNewPlaybackCanCompleteAgain() {
        val song = track(id = "repeat-ended", durationSec = 100)
        tracker.onPlaybackStarted(song)
        tracker.onProgress(90_000)
        tracker.onEnded()
        assertEquals(1, events.size)
        assertEquals(EventTypes.PLAY_COMPLETE, events.single().eventType)

        tracker.onPlaybackStarted(song)
        assertEquals(2, events.size)
        assertEquals(
            ListeningEvent("repeat-ended", EventTypes.REPEAT, 100, FIXED_TIME),
            events[1],
        )

        tracker.onProgress(80_000)
        assertEquals(3, events.size)
        assertEquals(EventTypes.PLAY_COMPLETE, events[2].eventType)
    }

    @Test
    fun repeatIsEmittedAfterHundredPercentEvenWithoutEndedCallback() {
        val song = track(id = "repeat-100", durationSec = 100)
        tracker.onPlaybackStarted(song)
        tracker.onProgress(100_000)
        assertEquals(1, events.size)

        tracker.onPlaybackStarted(song)
        assertEquals(2, events.size)
        assertEquals(EventTypes.REPEAT, events[1].eventType)
        assertEquals(100, events[1].listenPercent)
    }

    @Test
    fun repeatIsNotEmittedWithoutCompletion() {
        val song = track(id = "no-repeat", durationSec = 100)
        tracker.onPlaybackStarted(song)
        tracker.onProgress(50_000)
        assertTrue(events.isEmpty())

        tracker.onPlaybackStarted(song)
        assertTrue(events.isEmpty())
    }

    @Test
    fun repeatIsNotEmittedWhenAnotherTrackStartsAfterCompletion() {
        val first = track(id = "first", durationSec = 100)
        val second = track(id = "second", durationSec = 100)
        tracker.onPlaybackStarted(first)
        tracker.onProgress(100_000)
        assertEquals(1, events.size)

        tracker.onPlaybackStarted(second)
        assertEquals(1, events.size)
        tracker.onProgress(80_000)
        assertEquals(2, events.size)
        assertEquals("second", events[1].trackId)
        assertEquals(EventTypes.PLAY_COMPLETE, events[1].eventType)
    }

    @Test
    fun switchingTracksResetsProgressAndSkipState() {
        val first = track(id = "switch-a", durationSec = 60)
        val second = track(id = "switch-b", durationSec = 60)
        tracker.onPlaybackStarted(first)
        tracker.onProgress(5_000)
        tracker.onManualSwitch()
        assertEquals("switch-a", events.single().trackId)

        tracker.onPlaybackStarted(second)
        tracker.onProgress(2_000)
        tracker.onManualSwitch()
        assertEquals(2, events.size)
        assertEquals("switch-b", events[1].trackId)
        assertEquals(EventTypes.SKIP, events[1].eventType)
    }

    @Test
    fun resetDropsStateWithoutEvents() {
        tracker.onPlaybackStarted(track(id = "reset", durationSec = 60))
        tracker.onProgress(5_000)
        tracker.reset()

        tracker.onManualSwitch()
        tracker.onProgress(80_000)
        assertTrue(events.isEmpty())
    }

    @Test
    fun listenPercentCalculationClampsAndHandlesInvalidInput() {
        assertEquals(0, TrackEventTracker.calculateListenPercent(-1, 1_000))
        assertEquals(0, TrackEventTracker.calculateListenPercent(500, 0))
        assertEquals(0, TrackEventTracker.calculateListenPercent(0, 1_000))
        assertEquals(50, TrackEventTracker.calculateListenPercent(500, 1_000))
        assertEquals(29, TrackEventTracker.calculateListenPercent(29, 100))
        assertEquals(99, TrackEventTracker.calculateListenPercent(999, 1_000))
        assertEquals(100, TrackEventTracker.calculateListenPercent(1_000, 1_000))
        assertEquals(100, TrackEventTracker.calculateListenPercent(5_000, 1_000))
    }

    @Test
    fun emittedEventUsesInjectedRfc3339Timestamp() {
        tracker.onPlaybackStarted(track(id = "timestamp", durationSec = 10))
        tracker.onProgress(8_000)

        assertEquals("2026-12-26T10:00:00Z", events.single().occurredAt)
    }

    @Test
    fun defaultTimestampIsRfc3339Utc() {
        val collected = mutableListOf<ListeningEvent>()
        val defaultClockTracker = TrackEventTracker(emit = collected::add)
        defaultClockTracker.onPlaybackStarted(track(id = "clock", durationSec = 10))
        defaultClockTracker.onProgress(8_000)

        val occurredAt = collected.single().occurredAt
        assertTrue(
            Regex("""\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z""").matches(occurredAt),
            "Expected RFC3339 UTC timestamp, got: $occurredAt",
        )
    }

    private fun assertSkipAt(
        positionMs: Long,
        shouldEmit: Boolean,
        expectedType: String = EventTypes.SKIP,
        durationSec: Int = 60,
        expectedPercent: Int? = null,
    ) {
        val collected = mutableListOf<ListeningEvent>()
        val localTracker = TrackEventTracker(
            emit = collected::add,
            timestamp = { FIXED_TIME },
        )
        localTracker.onPlaybackStarted(
            track(id = "skip-$positionMs", durationSec = durationSec),
        )
        localTracker.onProgress(positionMs)
        localTracker.onManualSwitch()

        assertEquals(shouldEmit, collected.isNotEmpty(), "positionMs=$positionMs")
        if (shouldEmit) {
            assertEquals(expectedType, collected.single().eventType)
            expectedPercent?.let {
                assertEquals(it, collected.single().listenPercent)
            }
        }
    }

    private fun track(
        id: String?,
        durationSec: Int = 0,
        durationMs: Long = durationSec.toLong() * 1_000L,
        title: String = "Song",
    ): Track = Track(
        id = id,
        artist = "Artist",
        title = title,
        durationSec = (durationMs / 1_000L).toInt(),
    )

    private companion object {
        const val FIXED_TIME = "2026-12-26T10:00:00Z"
    }
}
