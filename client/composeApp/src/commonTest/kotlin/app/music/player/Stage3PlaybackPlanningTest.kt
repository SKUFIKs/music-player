package app.music.player

import app.music.domain.PROVIDER_SOUNDCLOUD
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.PlaybackState
import app.music.domain.PlaybackStatus
import app.music.domain.QueueItem
import app.music.domain.RelatedTrack
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class Stage3PlaybackPlanningTest {

    @Test
    fun planQueueClampsStartIndexAndPreservesRecommendationIds() {
        val first = QueueItem(track("first"), recommendationId = "rec-1")
        val second = QueueItem(track("second"), recommendationId = null)
        val items = listOf(first, second)

        val high = PlaybackQueuePlanner.planQueue(items, startIndex = 99)!!
        assertEquals(1, high.currentIndex)
        assertEquals("second", high.currentTrack.id)
        assertNull(high.currentRecommendationId)
        assertEquals(items, high.queueItems)
        assertEquals(listOf("first", "second"), high.queue.map { it.id })

        val negative = PlaybackQueuePlanner.planQueue(items, startIndex = -5)!!
        assertEquals(0, negative.currentIndex)
        assertEquals("first", negative.currentTrack.id)
        assertEquals("rec-1", negative.currentRecommendationId)

        assertNull(PlaybackQueuePlanner.planQueue(emptyList()))
        assertEquals(items, PlaybackQueuePlanner.planQueue(items)!!.queueItems)
    }

    @Test
    fun legacyTrackQueuePlanDegradesToQueueItemsWithoutRecommendationId() {
        val first = track("first")
        val second = track("second")

        val plan = PlaybackQueuePlanner.plan(second, listOf(first, second))

        assertEquals(1, plan.currentIndex)
        assertEquals("second", plan.currentTrack.id)
        assertNull(plan.currentRecommendationId)
        assertEquals(
            listOf(QueueItem(first, null), QueueItem(second, null)),
            plan.queueItems,
        )
    }

    @Test
    fun appendQueueKeepsExistingItemsAndIgnoresEmptyAppend() {
        val first = QueueItem(track("first"), "rec-1")
        val second = QueueItem(track("second"), "rec-2")

        assertEquals(listOf(first, second), PlaybackQueuePlanner.append(listOf(first), listOf(second)))
        assertEquals(listOf(first), PlaybackQueuePlanner.append(listOf(first), emptyList()))
        assertEquals(listOf(second), PlaybackQueuePlanner.append(emptyList(), listOf(second)))
    }

    @Test
    fun trimToCurrentDropsUnplayedTailAndKeepsCurrentItem() {
        val first = QueueItem(track("first"), "rec-1")
        val second = QueueItem(track("second"), "rec-2")
        val third = QueueItem(track("third"), "rec-3")

        assertEquals(
            listOf(second),
            PlaybackQueuePlanner.trimToCurrent(listOf(first, second, third), currentIndex = 1),
        )
        assertTrue(PlaybackQueuePlanner.trimToCurrent(emptyList(), currentIndex = 0).isEmpty())
        assertTrue(
            PlaybackQueuePlanner.trimToCurrent(listOf(first), currentIndex = 4).isEmpty(),
        )
    }

    @Test
    fun consecutiveSkipTrackerReportsSecondQuickSkipAndResetsOnCompletion() {
        val first = track("first")
        val second = track("second")
        val third = track("third")
        val tracker = ConsecutiveSkipTracker()
        val initial = PlaybackState(
            currentTrack = first,
            queue = listOf(first, second, third),
            queueItems = listOf(first, second, third).map { QueueItem(it) },
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
            positionMs = 1_000L,
            durationMs = 180_000L,
        )

        assertFalse(tracker.onPlayback(initial))
        val firstSkip = initial.copy(
            currentIndex = 1,
            currentTrack = second,
            positionMs = 2_000L,
        )
        assertFalse(tracker.onPlayback(firstSkip))
        val secondSkip = firstSkip.copy(
            currentIndex = 2,
            currentTrack = third,
            positionMs = 0L,
        )
        assertTrue(tracker.onPlayback(secondSkip))
        assertEquals(2, tracker.skipCount)

        tracker.reset()
        assertFalse(tracker.onPlayback(initial))
        assertFalse(
            tracker.onPlayback(initial.copy(currentIndex = 1, currentTrack = second)),
        )
        assertFalse(
            tracker.onPlayback(
                firstSkip.copy(positionMs = 150_000L),
            ),
        )
        assertFalse(
            tracker.onPlayback(secondSkip),
        )
    }

    @Test
    fun autoNextFollowsQueueOrderAndStopsAtTheLastItem() {
        assertEquals(1, PlaybackQueuePlanner.nextIndex(currentIndex = 0, queueSize = 3))
        assertEquals(2, PlaybackQueuePlanner.nextIndex(currentIndex = 1, queueSize = 3))
        assertNull(PlaybackQueuePlanner.nextIndex(currentIndex = 2, queueSize = 3))
        assertNull(PlaybackQueuePlanner.nextIndex(currentIndex = 0, queueSize = 1))
        assertNull(PlaybackQueuePlanner.nextIndex(currentIndex = 3, queueSize = 3))
    }

    @Test
    fun prefetchPlannerTriggersAtSeventyFivePercentAndOnlyWithNextTrack() {
        assertEquals(0L, PrefetchPlanner.thresholdMs(-1L))
        assertEquals(0L, PrefetchPlanner.thresholdMs(0L))
        assertEquals(75_000L, PrefetchPlanner.thresholdMs(100_000L))
        assertEquals(25_000L, PrefetchPlanner.remainingUntilThresholdMs(50_000L, 100_000L))
        assertEquals(0L, PrefetchPlanner.remainingUntilThresholdMs(80_000L, 100_000L))
        assertEquals(0L, PrefetchPlanner.remainingUntilThresholdMs(0L, 0L))

        assertFalse(PrefetchPlanner.shouldRequest(74_999L, 100_000L, 0, 2, false))
        assertTrue(PrefetchPlanner.shouldRequest(75_000L, 100_000L, 0, 2, false))
        assertTrue(PrefetchPlanner.shouldRequest(90_000L, 100_000L, 0, 2, false))
        assertFalse(PrefetchPlanner.shouldRequest(90_000L, 100_000L, 0, 2, true))
        assertFalse(PrefetchPlanner.shouldRequest(90_000L, 100_000L, 1, 2, false))
        assertFalse(PrefetchPlanner.shouldRequest(90_000L, 0L, 0, 2, false))
        assertFalse(PrefetchPlanner.shouldRequest(90_000L, 100_000L, -1, 2, false))
    }

    @Test
    fun extractedTrackMatcherChoosesBestYouTubeMusicCandidate() {
        val target = Track(
            id = "deezer-id",
            artist = "Rick Astley",
            title = "Never Gonna Give You Up",
            durationSec = 213,
            sources = listOf(TrackSource("deezer", "dz-1")),
        )
        val wrongTitle = Track(
            artist = "Rick Astley",
            title = "Another Song",
            durationSec = 213,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "wrong-title")),
        )
        val liveVersion = Track(
            artist = "Rick Astley",
            title = "Never Gonna Give You Up (Live)",
            durationSec = 213,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "live")),
        )
        val coverBand = Track(
            artist = "Cover Band",
            title = "Never Gonna Give You Up",
            durationSec = 213,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "cover")),
        )
        val exact = Track(
            artist = "Rick Astley",
            title = "Never Gonna Give You Up",
            durationSec = 214,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "exact")),
        )
        val nonYouTube = Track(
            artist = "Rick Astley",
            title = "Never Gonna Give You Up",
            durationSec = 213,
            sources = listOf(TrackSource(PROVIDER_SOUNDCLOUD, "sc")),
        )
        val blankYouTubeId = Track(
            artist = "Rick Astley",
            title = "Never Gonna Give You Up",
            durationSec = 213,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "   ")),
        )

        assertEquals(
            exact,
            ExtractedTrackMatcher.choose(
                target,
                listOf(wrongTitle, liveVersion, coverBand, nonYouTube, blankYouTubeId, exact),
            ),
        )
        assertNull(ExtractedTrackMatcher.choose(target, listOf(wrongTitle, nonYouTube)))
        assertNull(ExtractedTrackMatcher.choose(target, emptyList()))
        assertNull(
            ExtractedTrackMatcher.choose(
                target.copy(title = "   "),
                listOf(exact),
            ),
        )
    }

    @Test
    fun extractedTrackMatcherRejectsWeakPartialMatchWithoutArtistOrDuration() {
        val target = Track(
            artist = "Artist",
            title = "Long Song Title",
            durationSec = 200,
        )
        val weak = Track(
            artist = "Completely Different",
            title = "Long Song Title Remix",
            durationSec = 0,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "weak")),
        )

        assertNull(ExtractedTrackMatcher.choose(target, listOf(weak)))
    }

    @Test
    fun relatedSubmissionGateWaitsForBothOrdersAndEmitsOnlyOnce() {
        val related = listOf(RelatedTrack("yt-1", "Artist", "Title", 180))

        val idFirst = RelatedTracksSubmitGate()
        idFirst.onCanonicalTrackResolved("track-1")
        assertNull(idFirst.takeReadySubmission())
        idFirst.onStreamResolved(related)
        assertEquals(
            RelatedSubmission("track-1", related),
            idFirst.takeReadySubmission(),
        )
        assertNull(idFirst.takeReadySubmission())

        val streamFirst = RelatedTracksSubmitGate()
        streamFirst.onStreamResolved(related)
        assertNull(streamFirst.takeReadySubmission())
        streamFirst.onCanonicalTrackResolved("track-2")
        assertEquals(
            RelatedSubmission("track-2", related),
            streamFirst.takeReadySubmission(),
        )

        val blankId = RelatedTracksSubmitGate()
        blankId.onCanonicalTrackResolved("   ")
        blankId.onStreamResolved(related)
        assertNull(blankId.takeReadySubmission())
        blankId.onCanonicalTrackResolved(null)
        assertNull(blankId.takeReadySubmission())
    }

    private fun track(id: String?): Track =
        Track(id = id, artist = "Artist", title = "Title")
}
