package app.music.lyrics

import app.music.domain.LyricLine
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class LrcParserTest {

    @Test
    fun emptyOrBlankInputReturnsEmptyList() {
        assertTrue(LrcParser.parse("").isEmpty())
        assertTrue(LrcParser.parse("   \n\t  ").isEmpty())
        assertTrue(LrcParser.parse("[ar:Artist]\n[ti:Title]\n[length:03:45]").isEmpty())
    }

    @Test
    fun metadataAndUntimedLinesAreIgnored() {
        val raw = """
            [ar:Artist]
            [ti:Song]
            [al:Album]
            [by:Someone]
            [offset:+100]
            plain text without timestamp
            [00:05.00]First line
        """.trimIndent()

        assertEquals(
            listOf(LyricLine(timeMs = 5_000L, text = "First line")),
            LrcParser.parse(raw),
        )
    }

    @Test
    fun multipleTimecodesOnOneLineProduceMultipleEntries() {
        val raw = "[00:10.00][01:20.50]Chorus line"

        assertEquals(
            listOf(
                LyricLine(timeMs = 10_000L, text = "Chorus line"),
                LyricLine(timeMs = 80_500L, text = "Chorus line"),
            ),
            LrcParser.parse(raw),
        )
    }

    @Test
    fun fractionalTimecodesSupportOneTwoAndThreeDigits() {
        val raw = """
            [00:01.5]tenths
            [00:02.05]hundredths
            [00:03.005]milliseconds
            [00:04.123]three digits
            [00:05]whole seconds
        """.trimIndent()

        assertEquals(
            listOf(1_500L, 2_050L, 3_005L, 4_123L, 5_000L),
            LrcParser.parse(raw).map { it.timeMs },
        )
    }

    @Test
    fun parsedLinesAreSortedByTimeAndKeepSameTimeOrder() {
        val raw = """
            [00:30.00]third
            [00:10.00]first
            [00:20.00]second
            [00:20.00]second-b
        """.trimIndent()

        assertEquals(
            listOf("first", "second", "second-b", "third"),
            LrcParser.parse(raw).map { it.text },
        )
    }

    @Test
    fun emptyLyricTextLinesWithoutWordsAreSkipped() {
        val raw = """
            [00:01.00]
            [00:02.00]   
            [00:03.00]Actual words
        """.trimIndent()

        assertEquals(
            listOf(LyricLine(3_000L, "Actual words")),
            LrcParser.parse(raw),
        )
    }

    @Test
    fun enhancedWordTimingTagsAreStrippedFromText() {
        val line = LrcParser.parse("[00:12.34]<00:12.34>Hello <00:13.00>world").single()

        assertEquals(12_340L, line.timeMs)
        assertEquals("Hello world", line.text)
    }

    @Test
    fun activeLineIndexHandlesBeforeBetweenAndAfterLines() {
        val lines = listOf(
            LyricLine(1_000L, "one"),
            LyricLine(2_000L, "two"),
            LyricLine(3_000L, "three"),
        )

        assertEquals(-1, LrcParser.activeLineIndex(lines, -1L))
        assertEquals(-1, LrcParser.activeLineIndex(lines, 999L))
        assertEquals(0, LrcParser.activeLineIndex(lines, 1_000L))
        assertEquals(0, LrcParser.activeLineIndex(lines, 1_999L))
        assertEquals(1, LrcParser.activeLineIndex(lines, 2_000L))
        assertEquals(1, LrcParser.activeLineIndex(lines, 2_500L))
        assertEquals(2, LrcParser.activeLineIndex(lines, 3_000L))
        assertEquals(2, LrcParser.activeLineIndex(lines, 99_000L))
        assertEquals(-1, LrcParser.activeLineIndex(emptyList(), 1_000L))
    }

    @Test
    fun formatTimeMsFormatsMinutesAndSecondsAndClampsNegativeValues() {
        assertEquals("0:00", LrcParser.formatTimeMs(-500L))
        assertEquals("0:00", LrcParser.formatTimeMs(0L))
        assertEquals("0:05", LrcParser.formatTimeMs(5_999L))
        assertEquals("1:00", LrcParser.formatTimeMs(60_000L))
        assertEquals("1:01", LrcParser.formatTimeMs(61_001L))
        assertEquals("12:05", LrcParser.formatTimeMs(725_000L))
    }
}
