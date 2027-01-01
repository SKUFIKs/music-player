package app.music.player

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class UiProgressPollerTest {
    @Test
    fun ticksImmediatelyEvery500MsOnlyWhileUiIsActive() = runTest {
        var ticks = 0
        val poller = UiProgressPoller(scope = this, intervalMs = 500L) {
            ticks++
        }

        poller.setActive(true)
        runCurrent()
        assertTrue(poller.isRunning)
        assertEquals(1, ticks, "activation must refresh progress immediately")

        advanceTimeBy(499)
        runCurrent()
        assertEquals(1, ticks)

        advanceTimeBy(1)
        runCurrent()
        assertEquals(2, ticks)

        advanceTimeBy(1_500)
        runCurrent()
        assertEquals(5, ticks)

        poller.setActive(false)
        assertFalse(poller.isRunning)
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(5, ticks, "background UI must not poll progress")

        poller.setActive(true)
        runCurrent()
        assertEquals(6, ticks, "returning to foreground refreshes immediately")

        poller.stop()
        assertFalse(poller.isRunning)
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals(6, ticks)
    }
}
