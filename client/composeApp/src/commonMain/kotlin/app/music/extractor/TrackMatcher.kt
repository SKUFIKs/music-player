package app.music.extractor

import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Track
import kotlin.math.abs

const val MATCH_DURATION_TOLERANCE_SEC = 20

/**
 * Picks the best YouTube Music search result for a metadata-only track.
 * Candidates outside ±20 seconds are rejected when the target duration is
 * known. A non-exact title must belong to a compatible artist.
 */
fun selectBestTrackMatch(target: Track, candidates: List<Track>): Track? {
    val targetTitle = normalizeMatchText(target.title)
    val targetArtist = normalizeMatchText(target.artist)
    var best: Track? = null
    var bestScore = -1
    var bestDistance = Int.MAX_VALUE
    for (candidate in candidates) {
        val source = candidate.sources.firstOrNull {
            it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
        } ?: continue
        if (source.externalId.isBlank()) continue
        val distance = if (target.durationSec > 0) {
            if (candidate.durationSec <= 0) continue
            abs(candidate.durationSec - target.durationSec)
        } else {
            0
        }
        if (target.durationSec > 0 && distance > MATCH_DURATION_TOLERANCE_SEC) continue

        val candidateTitle = normalizeMatchText(candidate.title)
        val candidateArtist = normalizeMatchText(candidate.artist)
        val titleScore = titleMatchScore(candidateTitle, targetTitle)
        if (titleScore <= 0) continue
        val artistScore = artistMatchScore(candidateArtist, targetArtist)
        if (targetArtist.isNotEmpty() &&
            artistScore <= 0 &&
            !isGenericArtist(candidateArtist)
        ) {
            continue
        }
        val score = titleScore + artistScore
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
    containsAsWords(candidate, target) || containsAsWords(target, candidate) -> 50
    else -> {
        val common = commonTokenCount(candidate, target)
        if (common > 0) minOf(45, 30 + common * 10) else 0
    }
}

private fun artistMatchScore(candidate: String, target: String): Int = when {
    candidate.isEmpty() || target.isEmpty() -> 0
    candidate == target -> 40
    containsAsWords(candidate, target) || containsAsWords(target, candidate) -> 20
    commonTokenCount(candidate, target) > 0 -> 15
    else -> 0
}

private fun containsAsWords(haystack: String, needle: String): Boolean {
    if (needle.isEmpty()) return false
    var start = 0
    while (start <= haystack.length - needle.length) {
        val index = haystack.indexOf(needle, start)
        if (index < 0) return false
        val end = index + needle.length
        val leftBoundary = index == 0 || haystack[index - 1] == ' '
        val rightBoundary = end == haystack.length || haystack[end] == ' '
        if (leftBoundary && rightBoundary) return true
        start = index + 1
    }
    return false
}

private fun isGenericArtist(value: String): Boolean =
    value in setOf("unknown artist", "topic", "various artists", "va", "unknown")

private fun commonTokenCount(left: String, right: String): Int {
    val leftTokens = left.split(' ').filter(String::isNotEmpty).distinct()
    if (leftTokens.isEmpty()) return 0
    val rightTokens = right.split(' ').filter(String::isNotEmpty).toSet()
    return leftTokens.count { it in rightTokens }
}
