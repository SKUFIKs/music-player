package app.music.player

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Drives UI-only playback progress polling. It ticks immediately when the UI
 * becomes active, then every [intervalMs] while active and stops completely
 * when the Activity goes to the background. It never controls playback.
 */
internal class UiProgressPoller(
    private val scope: CoroutineScope,
    private val intervalMs: Long = DEFAULT_INTERVAL_MS,
    private val onTick: () -> Unit,
) {
    init {
        require(intervalMs > 0) { "intervalMs must be positive" }
    }

    private var job: Job? = null

    val isRunning: Boolean
        get() = job?.isActive == true

    fun setActive(active: Boolean) {
        job?.cancel()
        job = null
        if (!active) return

        job = scope.launch {
            onTick()
            while (isActive) {
                delay(intervalMs)
                onTick()
            }
        }
    }

    fun stop() {
        job?.cancel()
        job = null
    }

    companion object {
        const val DEFAULT_INTERVAL_MS = 500L
    }
}
