package app.music.player

/**
 * In-process bridge from MediaSession transport controls (notification and
 * Bluetooth headsets) to the player controller, which owns the queue and must
 * resolve a fresh stream URL before every track launch.
 */
internal object PlaybackNavigationDispatcher {
    @Volatile
    private var nextHandler: (() -> Unit)? = null

    @Volatile
    private var previousHandler: (() -> Unit)? = null

    fun register(next: () -> Unit, previous: () -> Unit) {
        nextHandler = next
        previousHandler = previous
    }

    fun unregister(next: () -> Unit, previous: () -> Unit) {
        if (nextHandler === next) nextHandler = null
        if (previousHandler === previous) previousHandler = null
    }

    fun requestNext(): Boolean {
        val handler = nextHandler ?: return false
        handler()
        return true
    }

    fun requestPrevious(): Boolean {
        val handler = previousHandler ?: return false
        handler()
        return true
    }
}
