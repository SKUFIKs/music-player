package app.music.player

import app.music.domain.EventTypes
import app.music.domain.ListeningEvent
import app.music.domain.Track
import kotlinx.datetime.Clock

/**
 * Pure listening-event state machine.
 *
 * The tracker consumes playback progress and explicit lifecycle actions from the
 * player controller. It never performs network or storage work itself: accepted
 * events are delivered through [emit] with a canonical backend track id and an
 * RFC3339 timestamp supplied by [timestamp].
 *
 * Rules:
 * - [EventTypes.PLAY_COMPLETE] at most once per playback when listened >= 75%.
 * - [EventTypes.SKIP] on a manual switch/stop after 1..20 seconds, unless the
 *   playback already reached completion.
 * - [EventTypes.SOFT_SKIP] on a manual switch/stop after 20 seconds while at
 *   most 50% of a known duration was heard (or when duration is unknown).
 * - [EventTypes.REPEAT] when the same track starts again after ending/100%.
 * - No event is emitted while the canonical track id is missing.
 * - Events caused by a queue item from the recommendation wave carry its
 *   `recommendationId`.
 */
class TrackEventTracker(
    private val emit: (ListeningEvent) -> Unit,
    private val timestamp: () -> String = { Clock.System.now().toString() },
    private val completionThresholdPercent: Int = DEFAULT_COMPLETION_PERCENT,
    private val skipMinMs: Long = DEFAULT_SKIP_MIN_MS,
    private val skipMaxMs: Long = DEFAULT_SKIP_MAX_MS,
    private val softSkipMaxPercent: Int = DEFAULT_SOFT_SKIP_MAX_PERCENT,
) {
    init {
        require(completionThresholdPercent in 1..100) {
            "completionThresholdPercent must be in 1..100"
        }
        require(skipMinMs >= 0) { "skipMinMs must be non-negative" }
        require(skipMaxMs >= skipMinMs) { "skipMaxMs must be >= skipMinMs" }
        require(softSkipMaxPercent in 0..100) {
            "softSkipMaxPercent must be in 0..100"
        }
    }

    private var session: Session? = null

    /**
     * Starts a new playback session from the beginning of [track]. If the previous
     * session was the same track and had finished (ended or reached 100%), a
     * repeat event is emitted before starting the fresh session.
     */
    fun onPlaybackStarted(
        track: Track,
        durationMs: Long = track.durationSec.toLong() * MILLIS_PER_SECOND,
        recommendationId: String? = null,
    ) {
        val previous = session
        val normalizedDuration = normalizeDuration(durationMs, track)
        val normalizedRecommendationId = recommendationId
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
        val completedPrevious = previous?.takeIf {
            PlaybackQueuePlanner.sameTrack(it.track, track) && it.isFinished
        }

        val fresh = Session(
            track = track,
            durationMs = normalizedDuration,
            recommendationId = normalizedRecommendationId,
        )
        session = fresh

        if (completedPrevious != null) {
            val trackId = completedPrevious.canonicalTrackId ?: fresh.canonicalTrackId
            if (trackId != null) {
                emitEvent(
                    trackId = trackId,
                    eventType = EventTypes.REPEAT,
                    listenPercent = completedPrevious.listenPercent,
                    recommendationId = completedPrevious.recommendationId
                        ?: normalizedRecommendationId,
                )
            }
        }
    }

    /**
     * Feeds the latest playback position. [durationMs] can be omitted when the
     * controller already supplied it on start; a positive value refreshes the
     * duration learned from the media player.
     */
    fun onProgress(positionMs: Long, durationMs: Long? = null) {
        val current = session ?: return
        if (durationMs != null && durationMs > 0) {
            current.durationMs = durationMs
        }
        current.recordPosition(positionMs)
        evaluateCompletion(current)
    }

    /**
     * Marks the active playback as naturally ended. Reaching the end always
     * counts as 100% and therefore emits play_complete once if it was not emitted
     * at the 75% threshold earlier.
     */
    fun onEnded(durationMs: Long? = null) {
        val current = session ?: return
        if (durationMs != null && durationMs > 0) {
            current.durationMs = durationMs
        }
        if (current.durationMs > 0) {
            current.recordPosition(current.durationMs)
        }
        current.ended = true
        evaluateCompletion(current)
    }

    /**
     * The user explicitly switched to another track. Emits skip or soft_skip at
     * most once for the current playback.
     */
    fun onManualSwitch() {
        emitSkipIfNeeded()
    }

    /**
     * The user explicitly stopped playback. Shares the same skip semantics and
     * de-duplication as [onManualSwitch].
     */
    fun onManualStop() {
        emitSkipIfNeeded()
    }

    /**
     * Attaches a canonical backend id (and optionally refreshed sources/metadata)
     * after /tracks/resolve-sync succeeds. If playback already crossed the
     * completion threshold while the id was unknown, play_complete is emitted
     * now, still at most once. An event that was due at a manual switch cannot be
     * emitted retroactively.
     */
    fun onCanonicalTrackResolved(track: Track) {
        val current = session ?: return
        if (!PlaybackQueuePlanner.sameTrack(current.track, track)) return
        current.track = current.track.copy(
            id = track.id?.takeIf { it.isNotBlank() } ?: current.track.id,
            sources = track.sources.ifEmpty { current.track.sources },
        )
        evaluateCompletion(current)
    }

    /**
     * Drops the active playback without emitting skip/repeat. Used on fatal
     * player errors, stop, and release.
     */
    fun reset() {
        session = null
    }

    private fun emitSkipIfNeeded() {
        val current = session ?: return
        if (current.skipHandled) return
        current.skipHandled = true

        if (current.completionReached || current.completionEmitted || current.isFinished) {
            return
        }
        val listenedMs = current.maxPositionMs
        val eventType = when {
            listenedMs in skipMinMs..skipMaxMs -> EventTypes.SKIP
            listenedMs > skipMaxMs &&
                (current.durationMs <= 0 || current.listenPercent <= softSkipMaxPercent) ->
                EventTypes.SOFT_SKIP
            else -> return
        }

        val trackId = current.canonicalTrackId ?: return
        emitEvent(
            trackId = trackId,
            eventType = eventType,
            listenPercent = current.listenPercent,
            recommendationId = current.recommendationId,
        )
    }

    private fun evaluateCompletion(current: Session) {
        if (!current.completionReached && current.reachedThreshold(completionThresholdPercent)) {
            current.completionReached = true
        }
        if (!current.completionReached || current.completionEmitted) return

        val trackId = current.canonicalTrackId ?: return
        current.completionEmitted = true
        emitEvent(
            trackId = trackId,
            eventType = EventTypes.PLAY_COMPLETE,
            listenPercent = current.listenPercent,
            recommendationId = current.recommendationId,
        )
    }

    private fun emitEvent(
        trackId: String,
        eventType: String,
        listenPercent: Int,
        recommendationId: String?,
    ) {
        emit(
            ListeningEvent(
                trackId = trackId,
                eventType = eventType,
                listenPercent = listenPercent.coerceIn(0, 100),
                occurredAt = timestamp(),
                recommendationId = recommendationId?.trim()?.takeIf { it.isNotEmpty() },
            ),
        )
    }

    private fun normalizeDuration(durationMs: Long, track: Track): Long {
        if (durationMs > 0) return durationMs
        return track.durationSec.toLong().coerceAtLeast(0) * MILLIS_PER_SECOND
    }

    private class Session(
        var track: Track,
        var durationMs: Long,
        val recommendationId: String?,
    ) {
        var maxPositionMs: Long = 0
        var completionReached: Boolean = false
        var completionEmitted: Boolean = false
        var skipHandled: Boolean = false
        var ended: Boolean = false

        val canonicalTrackId: String?
            get() = track.id?.takeIf { it.isNotBlank() }

        val isFinished: Boolean
            get() = ended || (durationMs > 0 && maxPositionMs >= durationMs)

        val listenPercent: Int
            get() = calculateListenPercent(maxPositionMs, durationMs)

        fun recordPosition(positionMs: Long) {
            val clamped = when {
                positionMs <= 0 -> 0
                durationMs > 0 -> positionMs.coerceAtMost(durationMs)
                else -> positionMs
            }
            if (clamped > maxPositionMs) maxPositionMs = clamped
        }

        fun reachedThreshold(thresholdPercent: Int): Boolean {
            if (durationMs <= 0) return false
            return calculateListenPercent(maxPositionMs, durationMs) >= thresholdPercent
        }
    }

    companion object {
        const val DEFAULT_COMPLETION_PERCENT = 75
        const val DEFAULT_SKIP_MIN_MS = 1_000L
        const val DEFAULT_SKIP_MAX_MS = 20_000L
        const val DEFAULT_SOFT_SKIP_MAX_PERCENT = 50

        private const val MILLIS_PER_SECOND = 1_000L

        fun calculateListenPercent(positionMs: Long, durationMs: Long): Int {
            if (positionMs <= 0 || durationMs <= 0) return 0
            val clamped = positionMs.coerceAtMost(durationMs)
            return (clamped * 100L / durationMs).toInt().coerceIn(0, 100)
        }
    }
}
