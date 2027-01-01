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
}
