package app.music.extractor

import app.music.domain.Track
import kotlin.math.abs

const val MATCH_DURATION_TOLERANCE_SEC = 20

/**
 * Picks the best YouTube Music search result for a metadata-only track.
 * When the target duration is known, only candidates within ±20 seconds are
 * eligible. Title/artist similarity ranks candidates, then duration distance.
 */
fun selectBestTrackMatch(target: Track, candidates: List<Track>): Track? {
    val targetTitle = normalizeMatchText(target.title)
    val targetArtist = normalizeMatchText(target.artist)
    var best: Track? = null
    var bestScore = -1
    var bestDistance = Int.MAX_VALUE
    for (candidate in candidates) {
        if (candidate.primarySource?.provider != app.music.domain.PROVIDER_YT_MUSIC ||
            candidate.primarySource?.externalId.isNullOrBlank()
        ) {
            continue
        }
        val distance = if (target.durationSec > 0) {
            if (candidate.durationSec <= 0) continue
            abs(candidate.durationSec - target.durationSec)
        } else {
            0
        }
        if (target.durationSec > 0 && distance > MATCH_DURATION_TOLERANCE_SEC) continue

        val score = titleMatchScore(normalizeMatchText(candidate.title), targetTitle) +
            artistMatchScore(normalizeMatchText(candidate.artist), targetArtist)
        if (score <= 0) continue
        if (score > bestScore || (score == bestScore && distance < bestDistance)) {
            best = candidate
            bestScore = score
            bestDistance = distance
        }
    }
    return best
}

private fun normalizeMatchText(value: String): String {
    val builder = StringBuilder()
    var lastSpace = true
    for (char in value.trim().lowercase()) {
        if (char.isLetterOrDigit()) {
            builder.append(char)
            lastSpace = false
        } else if (!lastSpace) {
            builder.append(' ')
            lastSpace = true
        }
    }
    return builder.toString().trim()
}

private fun titleMatchScore(candidate: String, target: String): Int = when {
    candidate.isEmpty() || target.isEmpty() -> 0
    candidate == target -> 100
    candidate.contains(target) || target.contains(candidate) -> 50
    else -> {
        val common = commonTokenCount(candidate, target)
        if (common > 0) minOf(45, 30 + common * 10) else 0
    }
}

private fun artistMatchScore(candidate: String, target: String): Int = when {
    candidate.isEmpty() || target.isEmpty() -> 0
    candidate == target -> 40
    candidate.contains(target) || target.contains(candidate) -> 20
    else -> 0
}

private fun commonTokenCount(left: String, right: String): Int {
    val leftTokens = left.split(' ').filter(String::isNotEmpty).distinct()
    if (leftTokens.isEmpty()) return 0
    val rightTokens = right.split(' ').filter(String::isNotEmpty).toSet()
    return leftTokens.count { it in rightTokens }
}
