package app.music.player

import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.QueueItem
import app.music.domain.RelatedTrack
import app.music.domain.Track
import kotlin.math.abs
import kotlin.random.Random

/**
 * Immutable snapshot of the queue that should be played and the selected index.
 */
data class PlaybackPlan(
    val queueItems: List<QueueItem>,
    val currentIndex: Int,
) {
    val queue: List<Track>
        get() = queueItems.map { it.track }

    val currentItem: QueueItem
        get() = queueItems[currentIndex]

    val currentTrack: Track
        get() = currentItem.track

    val currentRecommendationId: String?
        get() = currentItem.recommendationId
}

/**
 * Pure queue and track identity rules shared by the player controller and tracker.
 */
object PlaybackQueuePlanner {
    /**
     * Keeps the caller's queue when it contains [track]. If the queue is empty or
     * does not contain the selected track, the selected track is played alone so
     * playback never starts from an unrelated item.
     */
    fun plan(track: Track, queue: List<Track>): PlaybackPlan {
        if (queue.isEmpty()) {
            return PlaybackPlan(listOf(QueueItem(track = track)), 0)
        }
        val index = queue.indexOfFirst { sameTrack(it, track) }
        return if (index >= 0) {
            PlaybackPlan(queue.map { QueueItem(track = it) }, index)
        } else {
            PlaybackPlan(listOf(QueueItem(track = track)), 0)
        }
    }

    /**
     * Plans an explicit queue of [QueueItem]s, clamping the requested start
     * index into the valid range. Returns null only for an empty queue.
     */
    fun planQueue(items: List<QueueItem>, startIndex: Int = 0): PlaybackPlan? {
        if (items.isEmpty()) return null
        val index = startIndex.coerceIn(0, items.lastIndex)
        return PlaybackPlan(items, index)
    }

    fun append(current: List<QueueItem>, appended: List<QueueItem>): List<QueueItem> =
        if (appended.isEmpty()) current else current + appended

    /**
     * Keeps the currently playing item and drops the rest of the local tail.
     * Used when a dislike or two consecutive skips require a fresh wave while
     * current playback must not be interrupted.
     */
    fun trimToCurrent(items: List<QueueItem>, currentIndex: Int): List<QueueItem> =
        items.getOrNull(currentIndex)?.let(::listOf) ?: emptyList()

    fun nextIndex(currentIndex: Int, queueSize: Int): Int? {
        if (queueSize <= 0 || currentIndex !in 0 until queueSize) return null
        return if (currentIndex < queueSize - 1) currentIndex + 1 else null
    }

    fun previousIndex(currentIndex: Int): Int? =
        if (currentIndex > 0) currentIndex - 1 else null

    /**
     * Canonical id wins when both sides have one. Otherwise the primary source
     * is compared, with artist/title as the final metadata-only fallback.
     */
    fun sameTrack(first: Track, second: Track): Boolean {
        val firstId = first.id?.takeIf { it.isNotBlank() }
        val secondId = second.id?.takeIf { it.isNotBlank() }
        if (firstId != null && secondId != null) return firstId == secondId

        val firstSource = first.primarySource
        val secondSource = second.primarySource
        if (firstSource != null && secondSource != null) {
            return firstSource == secondSource
        }

        return first.artist == second.artist && first.title == second.title
    }
}

/**
 * Shuffles a queue without modifying the source collection. A no-op shuffle
 * for a multi-item list is rotated so pressing "Shuffle" visibly changes the
 * order for small queues as well.
 */
object PlaybackQueueShuffler {
    fun <T> shuffled(items: List<T>, random: Random = Random.Default): List<T> {
        if (items.size <= 1) return items.toList()
        val shuffled = items.toMutableList()
        for (index in shuffled.lastIndex downTo 1) {
            val swapIndex = random.nextInt(index + 1)
            val current = shuffled[index]
            shuffled[index] = shuffled[swapIndex]
            shuffled[swapIndex] = current
        }
        if (shuffled == items) {
            val first = shuffled.removeAt(0)
            shuffled.add(first)
        }
        return shuffled
    }
}

/**
 * Pure 75%-threshold prefetch decisions for the playback queue.
 */
object PrefetchPlanner {
    const val THRESHOLD_PERCENT = 75

    fun thresholdMs(durationMs: Long): Long {
        if (durationMs <= 0L) return 0L
        return (durationMs / 100L) * THRESHOLD_PERCENT +
            ((durationMs % 100L) * THRESHOLD_PERCENT) / 100L
    }

    fun remainingUntilThresholdMs(positionMs: Long, durationMs: Long): Long {
        if (durationMs <= 0L) return 0L
        return (thresholdMs(durationMs) - positionMs.coerceAtLeast(0L)).coerceAtLeast(0L)
    }

    fun shouldRequest(
        positionMs: Long,
        durationMs: Long,
        currentIndex: Int,
        queueSize: Int,
        alreadyRequestedOrReady: Boolean,
    ): Boolean {
        if (alreadyRequestedOrReady) return false
        if (PlaybackQueuePlanner.nextIndex(currentIndex, queueSize) == null) return false
        if (durationMs <= 0L) return false
        return positionMs.coerceAtLeast(0L) >= thresholdMs(durationMs)
    }
}

/**
 * Picks the best YouTube Music search match for a track that arrived without a
 * `yt_music` source (for example from Deezer). Matching prefers exact titles,
 * artist agreement and a close duration; unrelated titles are rejected.
 */
object ExtractedTrackMatcher {
    fun choose(target: Track, candidates: List<Track>): Track? {
        val targetTitle = normalize(target.title)
        if (targetTitle.isEmpty()) return null
        val targetArtist = normalize(target.artist)

        var best: Track? = null
        var bestScore = Int.MIN_VALUE
        var bestDurationDiff = Long.MAX_VALUE
        var bestKey = ""

        for (candidate in candidates) {
            val source = candidate.sources.firstOrNull {
                it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
            }
                ?: continue
            val candidateTitle = normalize(candidate.title)
            if (candidateTitle.isEmpty()) continue
            val titleScore = when {
                candidateTitle == targetTitle -> TITLE_EXACT_SCORE
                candidateTitle.contains(targetTitle) || targetTitle.contains(candidateTitle) ->
                    TITLE_PARTIAL_SCORE
                else -> continue
            }

            val candidateArtist = normalize(candidate.artist)
            val artistScore = when {
                targetArtist.isNotEmpty() && candidateArtist == targetArtist -> ARTIST_EXACT_SCORE
                targetArtist.isNotEmpty() &&
                    candidateArtist.isNotEmpty() &&
                    (candidateArtist.contains(targetArtist) ||
                        targetArtist.contains(candidateArtist)) -> ARTIST_PARTIAL_SCORE
                else -> 0
            }

            val durationDiff = if (target.durationSec > 0 && candidate.durationSec > 0) {
                abs(target.durationSec.toLong() - candidate.durationSec.toLong())
            } else {
                Long.MAX_VALUE
            }
            val durationScore = when {
                durationDiff <= 3L -> DURATION_CLOSE_SCORE
                durationDiff <= 10L -> DURATION_NEAR_SCORE
                durationDiff <= 30L -> DURATION_FAR_SCORE
                else -> 0
            }

            if (titleScore == TITLE_PARTIAL_SCORE &&
                artistScore == 0 &&
                durationScore == 0
            ) {
                continue
            }
            val score = titleScore + artistScore + durationScore
            val key = "${source.externalId}|${candidate.artist}|${candidate.title}"
            if (score > bestScore ||
                (score == bestScore && durationDiff < bestDurationDiff) ||
                (score == bestScore && durationDiff == bestDurationDiff && key < bestKey)
            ) {
                best = candidate
                bestScore = score
                bestDurationDiff = durationDiff
                bestKey = key
            }
        }
        return best
    }

    private fun normalize(value: String): String =
        value.trim()
            .lowercase()
            .replace(NON_WORD_REGEX, " ")
            .replace(MULTI_SPACE_REGEX, " ")
            .trim()

    private val NON_WORD_REGEX = Regex("""[^\p{L}\p{N}]+""")
    private val MULTI_SPACE_REGEX = Regex("""\s+""")
    private const val TITLE_EXACT_SCORE = 100
    private const val TITLE_PARTIAL_SCORE = 60
    private const val ARTIST_EXACT_SCORE = 40
    private const val ARTIST_PARTIAL_SCORE = 20
    private const val DURATION_CLOSE_SCORE = 30
    private const val DURATION_NEAR_SCORE = 15
    private const val DURATION_FAR_SCORE = 5
}

data class RelatedSubmission(
    val trackId: String,
    val items: List<RelatedTrack>,
)

/**
 * Coordinates related-track submission across two independent async results:
 * resolve-sync (canonical id) and stream extraction (relatedItems). Whichever
 * arrives last triggers exactly one submission for the playback generation.
 */
class RelatedTracksSubmitGate {
    private var canonicalTrackId: String? = null
    private var relatedTracks: List<RelatedTrack>? = null
    private var submitted = false

    fun onCanonicalTrackResolved(trackId: String?) {
        if (submitted) return
        val normalized = trackId?.takeIf { it.isNotBlank() } ?: return
        canonicalTrackId = normalized
    }

    fun onStreamResolved(items: List<RelatedTrack>) {
        if (submitted) return
        relatedTracks = items
    }

    fun takeReadySubmission(): RelatedSubmission? {
        if (submitted) return null
        val trackId = canonicalTrackId ?: return null
        val items = relatedTracks ?: return null
        submitted = true
        return RelatedSubmission(trackId = trackId, items = items)
    }
}
