package app.music.player

import app.music.domain.AudioStreamOption
import app.music.domain.ResolvedAudioStream
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PlaybackRecoveryTest {
    @Test
    fun playbackErrorIncludesCodeHttpStatusAndBriefReason() {
        val forbidden = formatPlaybackErrorMessage("ERROR_CODE_IO_BAD_HTTP_STATUS", 403)
        assertTrue(forbidden.contains("ERROR_CODE_IO_BAD_HTTP_STATUS"))
        assertTrue(forbidden.contains("HTTP 403"))
        assertTrue(forbidden.contains("Доступ к аудиопотоку запрещён"))
        assertFalse(forbidden.contains("Source error", ignoreCase = true))

        val gone = formatPlaybackErrorMessage("ERROR_CODE_IO_BAD_HTTP_STATUS", 410)
        assertTrue(gone.contains("ERROR_CODE_IO_BAD_HTTP_STATUS"))
        assertTrue(gone.contains("HTTP 410"))
        assertTrue(gone.contains("устарел"))

        val timeout = formatPlaybackErrorMessage("ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT", null)
        assertTrue(timeout.contains("ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT"))
        assertTrue(timeout.contains("Таймаут"))
        assertFalse(timeout.contains("HTTP"))
    }

    @Test
    fun only403And410TriggerFallbackCandidates() {
        assertTrue(shouldTryAnotherAudioStream(403))
        assertTrue(shouldTryAnotherAudioStream(410))
        assertFalse(shouldTryAnotherAudioStream(404))
        assertFalse(shouldTryAnotherAudioStream(500))
        assertFalse(shouldTryAnotherAudioStream(null))
    }

    @Test
    fun transientHttpAndNetworkErrorsUseBoundedBackoffRetries() {
        for (status in listOf(401, 429, 500, 502, 503, 504)) {
            assertTrue(isTransientPlaybackStatus(status), "status $status must be transient")
            assertTrue(
                shouldRecoverPlaybackError(status, "ERROR_CODE_IO_BAD_HTTP_STATUS"),
                "status $status must be recovered",
            )
            assertEquals(2, maxFreshRecoveryAttempts(status, "ERROR_CODE_IO_BAD_HTTP_STATUS"))
            assertEquals(
                300L,
                playbackRecoveryDelayMs(status, "ERROR_CODE_IO_BAD_HTTP_STATUS", 1),
            )
            assertEquals(
                800L,
                playbackRecoveryDelayMs(status, "ERROR_CODE_IO_BAD_HTTP_STATUS", 2),
            )
        }
        assertTrue(
            shouldRecoverPlaybackError(null, "ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT"),
        )
        assertEquals(
            2,
            maxFreshRecoveryAttempts(null, "ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT"),
        )
        assertFalse(shouldRecoverPlaybackError(404, "ERROR_CODE_IO_BAD_HTTP_STATUS"))
        assertFalse(
            shouldRecoverPlaybackError(null, "ERROR_CODE_DECODING_FAILED"),
        )
        assertEquals(0L, playbackRecoveryDelayMs(403, "ERROR_CODE_IO_BAD_HTTP_STATUS", 1))
    }

    @Test
    fun transientPlaybackErrorTextExplainsServerAvailability() {
        val unavailable = formatPlaybackErrorMessage(
            "ERROR_CODE_IO_BAD_HTTP_STATUS",
            502,
        )
        assertTrue(unavailable.contains("HTTP 502"))
        assertTrue(unavailable.contains("временно недоступен"))

        val unauthorized = formatPlaybackErrorMessage(
            "ERROR_CODE_IO_BAD_HTTP_STATUS",
            401,
        )
        assertTrue(unauthorized.contains("обновить сессию"))
    }

    @Test
    fun nextAudioCandidateIndexWalksFallbackListAndStopsAtEnd() {
        assertEquals(0, nextAudioCandidateIndex(candidateCount = 3, currentIndex = -1))
        assertEquals(1, nextAudioCandidateIndex(candidateCount = 3, currentIndex = 0))
        assertEquals(2, nextAudioCandidateIndex(candidateCount = 3, currentIndex = 1))
        assertNull(nextAudioCandidateIndex(candidateCount = 3, currentIndex = 2))
        assertNull(nextAudioCandidateIndex(candidateCount = 0, currentIndex = -1))
    }

    @Test
    fun playableCandidatesKeepPrimaryFirstAndDeduplicateFallbacks() {
        val stream = ResolvedAudioStream(
            url = "https://a/primary",
            mimeType = "audio/mp4",
            bitrate = 128,
            candidates = listOf(
                AudioStreamOption("https://a/primary", "audio/mp4", 128),
                AudioStreamOption("https://a/opus", "audio/webm", 160),
                AudioStreamOption("https://a/opus", "audio/webm", 160),
                AudioStreamOption(" ", "audio/mp4", 256),
                AudioStreamOption("https://a/m4a-256", "audio/mp4", 256),
            ),
        )

        assertEquals(
            listOf("https://a/primary", "https://a/opus", "https://a/m4a-256"),
            stream.playableCandidates.map { it.url },
        )
    }
}
