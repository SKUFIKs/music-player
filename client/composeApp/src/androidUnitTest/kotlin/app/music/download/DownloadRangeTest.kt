package app.music.download

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DownloadRangeTest {

    @Test
    fun parsesBoundedContentRangeFromRelayChunks() {
        assertEquals(
            DownloadContentRange(start = 0, end = 524_287, total = 12_582_912),
            parseDownloadContentRange("bytes 0-524287/12582912"),
        )
        assertEquals(
            DownloadContentRange(start = 524_288, end = 1_048_575, total = 12_582_912),
            parseDownloadContentRange("bytes 524288-1048575/12582912"),
        )
        assertEquals(
            DownloadContentRange(start = 0, end = 99, total = null),
            parseDownloadContentRange("bytes 0-99/*"),
        )
    }

    @Test
    fun rejectsMissingOrMalformedContentRange() {
        assertNull(parseDownloadContentRange(null))
        assertNull(parseDownloadContentRange(""))
        assertNull(parseDownloadContentRange("items 0-10/20"))
        assertNull(parseDownloadContentRange("bytes 0-10"))
        assertNull(parseDownloadContentRange("bytes 10-5/20"))
        assertNull(parseDownloadContentRange("bytes 0-20/20"))
    }

    @Test
    fun rejectsLegacySingleChunkDownloadsButKeepsCompleteFiles() {
        assertFalse(isUsableDownloadedFileSize(0L))
        assertFalse(isUsableDownloadedFileSize(512L * 1024L))
        assertTrue(isUsableDownloadedFileSize(512L * 1024L - 1L))
        assertTrue(isUsableDownloadedFileSize(512L * 1024L + 1L))
        assertTrue(isUsableDownloadedFileSize(2_330_000L))
    }

    @Test
    fun enforcesMaximumSingleTrackDownloadSize() {
        assertTrue(isTrackSizeWithinLimit(0L))
        assertTrue(isTrackSizeWithinLimit(MAX_TRACK_DOWNLOAD_BYTES))
        assertFalse(isTrackSizeWithinLimit(MAX_TRACK_DOWNLOAD_BYTES + 1L))
        assertFalse(isTrackSizeWithinLimit(-1L))
    }

    @Test
    fun retriesOnlyTransientHttpStatuses() {
        assertTrue(isRetryableDownloadStatus(401))
        assertTrue(isRetryableDownloadStatus(408))
        assertTrue(isRetryableDownloadStatus(429))
        assertTrue(isRetryableDownloadStatus(500))
        assertTrue(isRetryableDownloadStatus(502))
        assertTrue(isRetryableDownloadStatus(599))
        assertFalse(isRetryableDownloadStatus(400))
        assertFalse(isRetryableDownloadStatus(403))
        assertFalse(isRetryableDownloadStatus(404))
        assertFalse(isRetryableDownloadStatus(410))
    }

    @Test
    fun chunkRetryBackoffGrowsAndIsBounded() {
        assertEquals(500L, chunkRetryDelayMs(1, jitterFraction = 0.0))
        assertEquals(1_000L, chunkRetryDelayMs(2, jitterFraction = 0.0))
        assertEquals(2_000L, chunkRetryDelayMs(3, jitterFraction = 0.0))
        assertEquals(4_000L, chunkRetryDelayMs(4, jitterFraction = 0.0))
        assertEquals(4_000L, chunkRetryDelayMs(10, jitterFraction = 0.0))
        assertEquals(400L, chunkRetryDelayMs(1, jitterFraction = -0.2))
        assertEquals(600L, chunkRetryDelayMs(1, jitterFraction = 0.2))
    }

    @Test
    fun resumesPartialChunkAtTheNextByteOffset() {
        val partial = DownloadedChunk(
            bytesWritten = 200_000,
            contentRangeStart = 0,
            totalBytes = 2_000_000,
            mimeType = "audio/webm",
            complete = false,
        )
        val remainder = DownloadedChunk(
            bytesWritten = 324_288,
            contentRangeStart = 200_000,
            totalBytes = 2_000_000,
            mimeType = "audio/webm",
            complete = true,
        )
        val merged = mergeDownloadedChunks(partial, remainder)
        assertEquals(524_288, merged.bytesWritten)
        assertEquals(0, merged.contentRangeStart)
        assertEquals(2_000_000, merged.totalBytes)
        assertTrue(merged.complete)
    }

    @Test
    fun limitsChunkAttemptsForTransientFailures() {
        assertEquals(4, CHUNK_MAX_ATTEMPTS)
    }
}
