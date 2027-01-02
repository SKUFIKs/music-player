package app.music.player

import app.music.domain.PlaybackState
import app.music.domain.PlaybackStatus

/**
 * Derives consecutive quick skips from playback state transitions. Natural
 * completion (>=75% or ENDED) breaks the streak, while an internal navigation
 * can be explicitly ignored by calling [reset] before it.
 */
class ConsecutiveSkipTracker(
    private val completionThresholdPercent: Int = 75,
) {
    private var lastTrackKey: String? = null
    private var lastPositionMs: Long = 0L
    private var lastDurationMs: Long = 0L
    private var lastStatus: PlaybackStatus? = null
    private var consecutiveSkips: Int = 0

    val skipCount: Int
        get() = consecutiveSkips

    fun reset() {
        lastTrackKey = null
        lastPositionMs = 0L
        lastDurationMs = 0L
        lastStatus = null
        consecutiveSkips = 0
    }

    fun resetStreak() {
        consecutiveSkips = 0
    }

    /**
     * Feeds a playback snapshot and returns true exactly when the transition
     * from the previous track completes a streak of two skips.
     */
    fun onPlayback(playback: PlaybackState): Boolean {
        val track = playback.currentTrack
        if (track == null) {
            reset()
            return false
        }
        val key = track.playbackKey
        val previousKey = lastTrackKey
        if (previousKey == null) {
            remember(playback, key)
            return false
        }
        if (previousKey == key) {
            remember(playback, key)
            if (lastStatus == PlaybackStatus.ENDED || isCompleteProgress(playback)) {
                consecutiveSkips = 0
            }
            return false
        }

        val wasSkip = lastStatus.let {
            it != null &&
                it != PlaybackStatus.ENDED &&
                it != PlaybackStatus.IDLE &&
                it != PlaybackStatus.ERROR &&
                !isCompleteProgress(
                    lastPositionMs,
                    lastDurationMs,
                    fallbackDurationMs = 0L,
                )
        }
        if (wasSkip) {
            consecutiveSkips++
        } else {
            consecutiveSkips = 0
        }
        remember(playback, key)
        return consecutiveSkips >= 2
    }

    private fun remember(playback: PlaybackState, key: String) {
        lastTrackKey = key
        lastPositionMs = playback.positionMs.coerceAtLeast(0L)
        lastDurationMs = effectiveDurationMs(playback)
        lastStatus = playback.status
    }

    private fun isCompleteProgress(playback: PlaybackState): Boolean =
        isCompleteProgress(
            playback.positionMs,
            effectiveDurationMs(playback),
            fallbackDurationMs = 0L,
        )

    private fun isCompleteProgress(
        positionMs: Long,
        durationMs: Long,
        fallbackDurationMs: Long,
    ): Boolean {
        val duration = if (durationMs > 0L) durationMs else fallbackDurationMs
        if (duration <= 0L) return false
        val percent = (positionMs.coerceAtLeast(0L) * 100L / duration).toInt()
        return percent >= completionThresholdPercent
    }

    private fun effectiveDurationMs(playback: PlaybackState): Long {
        if (playback.durationMs > 0L) return playback.durationMs
        return playback.currentTrack?.durationSec
            ?.toLong()
            ?.coerceAtLeast(0L)
            ?.times(MILLIS_PER_SECOND)
            ?: 0L
    }

    private companion object {
        const val MILLIS_PER_SECOND = 1_000L
    }
}
